// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"net/url"
	"sort"
	"strings"
)

// linkHosts lists the addresses this server answers under (bootstrap
// server.hosts), so the web app opens links that agents wrote with any of
// them (the public URL, the tunnel, a LAN address) inside the app instead of
// a new browser tab (web/js/ark-link-model.js). Entries are "host:port", or a
// bare host from ARK_ALLOWED_HOSTS (default web ports for link navigation).
func (a *App) linkHosts() []string {
	seen := map[string]bool{}
	add := func(h string) {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			seen[h] = true
		}
	}
	addURL := func(raw string) {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || u.Hostname() == "" {
			return
		}
		port := u.Port()
		if port == "" {
			port = "80"
			if u.Scheme == "https" {
				port = "443"
			}
		}
		host := u.Hostname()
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		add(host + ":" + port)
	}
	addURL(a.publicURL)
	addURL(a.mobilePublicURL())
	a.mu.Lock()
	for h := range a.allowedHosts {
		if _, ok, valid := urlPort(h); ok && valid {
			add(h)
		}
	}
	a.mu.Unlock()
	for h := range a.extraHosts {
		add(h)
	}
	out := make([]string, 0, len(seen))
	for h := range seen {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}
