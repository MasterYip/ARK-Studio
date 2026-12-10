// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Client calls an ARK Studio server's /api/agent/v1 endpoints using the
// session's environment variables (ARK_URL, ARKT/ARK_AGENT_TOKEN/ARK_TOKEN,
// ARK_PROJECT, ARK_SESSION_ID, ARK_HOST_ID). Tokens are read from env on
// demand and never written to disk or echoed in logs.
type Client struct {
	BaseURL   string
	Token     string
	Project   string
	SessionID string
	HostID    string
	HTTP      *http.Client
}

// ClientFromEnv constructs a Client from standard ARK session environment variables.
func ClientFromEnv() *Client {
	base := strings.TrimSpace(os.Getenv("ARK_URL"))
	if base == "" {
		base = "http://127.0.0.1:8443"
	}
	base = strings.TrimRight(base, "/")
	if !strings.HasSuffix(base, "/api/agent/v1") {
		base += "/api/agent/v1"
	}
	tok := firstEnv("ARKT", "ARK_AGENT_TOKEN", "ARK_TOKEN")
	proj := firstEnv("ARK_PROJECT", "ARK_TASK_PROJECT")
	sess := firstEnv("ARK_SESSION_ID", "ARK_TASK_SESSION")
	host := firstEnv("ARK_HOST_ID")
	return &Client{
		BaseURL:   base,
		Token:     tok,
		Project:   proj,
		SessionID: sess,
		HostID:    host,
		HTTP:      &http.Client{Timeout: 30 * time.Second},
	}
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

// Do performs a JSON request to path (relative to /api/agent/v1) and returns
// the raw JSON response bytes.
func (c *Client) Do(ctx context.Context, method, path string, query url.Values, body any) ([]byte, int, error) {
	u := strings.TrimRight(c.BaseURL, "/") + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, reader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if c.Project != "" {
		req.Header.Set("X-ARK-Project", c.Project)
	}
	if c.SessionID != "" {
		req.Header.Set("X-ARK-Session", c.SessionID)
	}
	if c.HostID != "" {
		req.Header.Set("X-ARK-Host", c.HostID)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode >= 400 {
		return data, resp.StatusCode, fmt.Errorf("ARK API %s %s returned HTTP %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return data, resp.StatusCode, nil
}
