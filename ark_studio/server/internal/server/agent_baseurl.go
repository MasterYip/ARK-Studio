// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"fmt"
	"net/http"
	"strings"
)

// agentBaseURL constructs a scheme-accurate base URL for ARK-launched agent
// sessions and MCP clients (T-0941: fixes hardcoded http:// causing HTTP 400
// on HTTPS-only reverse proxies / :8443 ports).
func (a *App) agentBaseURL(host string, r *http.Request) string {
	host = strings.TrimSpace(host)
	if host == "" {
		if a != nil && a.Port > 0 {
			return fmt.Sprintf("http://127.0.0.1:%d", a.Port)
		}
		return ""
	}
	scheme := "http"
	if r != nil {
		if r.TLS != nil {
			scheme = "https"
		} else if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto != "" {
			if first, _, _ := strings.Cut(proto, ","); strings.EqualFold(strings.TrimSpace(first), "https") {
				scheme = "https"
			}
		}
	}
	if scheme == "http" {
		if strings.HasSuffix(host, ":443") || strings.HasSuffix(host, ":8443") {
			scheme = "https"
		} else if a != nil {
			pub := strings.ToLower(strings.TrimSpace(a.PublicURL()))
			if strings.HasPrefix(pub, "https://") {
				if pubHost := strings.TrimPrefix(pub, "https://"); pubHost != "" {
					pubHost, _, _ = strings.Cut(pubHost, "/")
					if strings.EqualFold(pubHost, host) {
						scheme = "https"
					}
				}
			}
		}
	}
	return scheme + "://" + host
}
