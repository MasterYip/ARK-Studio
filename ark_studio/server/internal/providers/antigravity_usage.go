// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

// Antigravity CLI quota (agy 1.5.21+).  `agy -p /usage --output-format
// json` answers from Google's quota service without a model call
// (num_turns 0, no tokens): the result's command.data has groups (Gemini
// models; Claude and GPT models), each with buckets {id, name, window
// ("5h" | "weekly"), remaining_fraction, reset_time}.  A reset_time of
// 1970-01-01 means the bucket was not used yet.  A GEMINI_API_KEY sign-in
// has no account quota (agy exits with code 2).
//
// AntigravityUsage turns that into the rate-limit shape of ratelimits.go:
// {source: "antigravity", at, status, windows: [{name, group,
// window_minutes, used_percent, remaining_percent, resets_at}]}.

import (
	"encoding/json"
	"math"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

// AntigravityUsageArgs are agy's arguments for the quota (the account's
// --gemini_dir goes after them).
var AntigravityUsageArgs = []string{"-p", "/usage", "--output-format", "json"}

type agyBucket struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Window            string   `json:"window"`
	RemainingFraction *float64 `json:"remaining_fraction"`
	ResetTime         string   `json:"reset_time"`
}

type agyUsage struct {
	Status  string `json:"status"`
	Command *struct {
		Name string `json:"name"`
		Data struct {
			Groups []struct {
				Name    string      `json:"name"`
				Buckets []agyBucket `json:"buckets"`
			} `json:"groups"`
		} `json:"data"`
	} `json:"command"`
	Result *agyUsage `json:"result"`
}

func agyWindowMinutes(w string) int64 {
	switch strings.ToLower(strings.TrimSpace(w)) {
	case "5h":
		return 300
	case "weekly", "week", "7d":
		return 7 * 24 * 60
	case "daily", "day", "24h":
		return 24 * 60
	}
	if d, err := time.ParseDuration(strings.ToLower(w)); err == nil && d > 0 {
		return int64(d / time.Minute)
	}
	return 0
}

// agyGroupName shortens "Claude and GPT models" / "Gemini Models".
func agyGroupName(name string) string {
	name = strings.TrimSpace(name)
	low := strings.ToLower(name)
	switch {
	case strings.HasPrefix(low, "gemini"):
		return "Gemini"
	case strings.Contains(low, "claude") || strings.Contains(low, "gpt"):
		return "Claude/GPT"
	}
	name = strings.TrimSuffix(strings.TrimSuffix(name, " models"), " Models")
	return cleanText(name, 40)
}

func cleanText(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}

// AntigravityUsage parses the JSON (or stream-json) output of `agy -p
// /usage`; nil when it holds no quota.
func AntigravityUsage(out []byte, at time.Time) *pyjson.Object {
	var doc *agyUsage
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var u agyUsage
		if json.Unmarshal([]byte(line), &u) != nil {
			continue
		}
		if u.Result != nil && u.Result.Command != nil {
			u = *u.Result
		}
		if u.Command != nil && len(u.Command.Data.Groups) > 0 {
			doc = &u
		}
	}
	if doc == nil {
		var u agyUsage
		if json.Unmarshal(out, &u) == nil && u.Command != nil && len(u.Command.Data.Groups) > 0 {
			doc = &u
		}
	}
	if doc == nil {
		return nil
	}
	windows := []any{}
	totalGroups := 0
	exhaustedGroups := 0
	for _, g := range doc.Command.Data.Groups {
		group := agyGroupName(g.Name)
		groupHasBucket := false
		groupExhausted := false
		for _, b := range g.Buckets {
			if b.RemainingFraction == nil {
				continue
			}
			groupHasBucket = true
			rem := math.Max(0, math.Min(1, *b.RemainingFraction))
			w := pyjson.NewObject("name", strings.TrimSpace(group+" "+b.Window), "group", group, "bucket", cleanText(b.ID, 40),
				"used_percent", math.Round((1-rem)*1000)/10, "remaining_percent", math.Round(rem*1000)/10)
			if m := agyWindowMinutes(b.Window); m > 0 {
				w.Set("window_minutes", m)
			}
			if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(b.ResetTime)); err == nil && t.Year() > 1971 {
				w.Set("resets_at", t.UTC().Format(time.RFC3339))
			}
			if rem <= 0 {
				groupExhausted = true
			}
			windows = append(windows, w)
		}
		if groupHasBucket {
			totalGroups++
			if groupExhausted {
				exhaustedGroups++
			}
		}
	}
	if len(windows) == 0 {
		return nil
	}
	status := "allowed"
	if totalGroups > 0 && exhaustedGroups == totalGroups {
		status = "rejected"
	} else if exhaustedGroups > 0 {
		status = "allowed_warning"
	}
	return pyjson.NewObject("source", "antigravity", "at", at.UTC().Format(time.RFC3339), "status", status, "windows", windows)
}
