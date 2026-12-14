// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

// DefaultIgnoredActivityTagPrefixes are organizational/housekeeping tag
// namespaces excluded from node activity by default (T-0606), so reorganizing
// research lines (branch:) or structural metadata tags does not falsely mark
// quiet historical nodes as recently active.
var DefaultIgnoredActivityTagPrefixes = []string{"branch", "line", "area", "seq", "pin"}

// GraphActivityOptions controls how GraphActivity filters non-substantive
// tag-only updates (T-0606).
type GraphActivityOptions struct {
	IgnoreMetaTags     bool
	IgnoredTagPrefixes []string // optional override; empty uses project defaults
}

var derivedActivityTagPrefixes = map[string]bool{
	"type": true, "status": true, "importance": true, "needs": true,
}

// recordTagDiff attaches non-derived tags_added / tags_removed lists onto a
// unit.update activity detail object so GraphActivity can precisely exclude
// housekeeping tag edits without losing the full audit trail.
func recordTagDiff(detail *pyjson.Object, oldTags, newTags []string) {
	oldSet := make(map[string]bool, len(oldTags))
	for _, t := range oldTags {
		if !isDerivedActivityTag(t) {
			oldSet[t] = true
		}
	}
	newSet := make(map[string]bool, len(newTags))
	for _, t := range newTags {
		if !isDerivedActivityTag(t) {
			newSet[t] = true
		}
	}
	var added, removed []string
	for t := range newSet {
		if !oldSet[t] {
			added = append(added, t)
		}
	}
	for t := range oldSet {
		if !newSet[t] {
			removed = append(removed, t)
		}
	}
	sort.Strings(added)
	sort.Strings(removed)
	if len(added) > 0 {
		detail.Set("tags_added", toAnyStrings(added))
	}
	if len(removed) > 0 {
		detail.Set("tags_removed", toAnyStrings(removed))
	}
}

func isDerivedActivityTag(tag string) bool {
	ns, _, ok := strings.Cut(strings.ToLower(strings.TrimSpace(tag)), ":")
	return ok && derivedActivityTagPrefixes[ns]
}

// ParseIgnoredTagPrefixes splits a comma-separated list of tag prefixes into
// normalized lowercase namespace names (without trailing ":").
func ParseIgnoredTagPrefixes(raw string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		p := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(part), ":"))
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

func (s *Store) effectiveIgnoredActivityTagPrefixes(custom []string) ([]string, map[string]bool) {
	var src []string
	if len(custom) > 0 {
		src = custom
	} else {
		bp := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s.BranchPrefix()), ":"))
		if bp != "" {
			src = append(src, bp)
		}
		src = append(src, DefaultIgnoredActivityTagPrefixes...)
	}
	seen := make(map[string]bool, len(src))
	out := make([]string, 0, len(src))
	for _, raw := range src {
		p := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), ":"))
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out, seen
}

type activityTagDetail struct {
	Fields      []string `json:"fields"`
	TagsAdded   []string `json:"tags_added"`
	TagsRemoved []string `json:"tags_removed"`
}

func isIgnoredActivityRow(action, detailJSON string, ignoredPrefixes map[string]bool) bool {
	if action != "unit.update" || len(ignoredPrefixes) == 0 {
		return false
	}
	if !strings.Contains(detailJSON, `"tags"`) {
		return false
	}
	var d activityTagDetail
	if err := json.Unmarshal([]byte(detailJSON), &d); err != nil {
		return false
	}
	if len(d.Fields) != 1 || d.Fields[0] != "tags" {
		return false
	}
	// Historical pre-T-0606 tag-only updates have no tags_added/tags_removed
	// breakdown (including batch branch renames/assignments): skip them when
	// housekeeping tag exclusion is enabled so reorganized old nodes recover
	// their true substantive activity immediately.
	if len(d.TagsAdded) == 0 && len(d.TagsRemoved) == 0 {
		return true
	}
	for _, tag := range d.TagsAdded {
		ns, _, ok := strings.Cut(strings.ToLower(strings.TrimSpace(tag)), ":")
		if !ok || !ignoredPrefixes[ns] {
			return false
		}
	}
	for _, tag := range d.TagsRemoved {
		ns, _, ok := strings.Cut(strings.ToLower(strings.TrimSpace(tag)), ":")
		if !ok || !ignoredPrefixes[ns] {
			return false
		}
	}
	return true
}

// GraphActivity (Go only) feeds the force graph's activity mode
// (GET /api/graph/activity): per live unit the time of its last substantive
// activity row and how many rows fall in the last `days` days.
func (s *Store) GraphActivity(ctx context.Context, days int64) (*pyjson.Object, error) {
	return s.GraphActivityWithOptions(ctx, days, GraphActivityOptions{IgnoreMetaTags: true})
}

// GraphActivityWithOptions computes per-unit last activity and recent count,
// optionally excluding non-substantive housekeeping tag edits (T-0606).
func (s *Store) GraphActivityWithOptions(ctx context.Context, days int64, opts GraphActivityOptions) (*pyjson.Object, error) {
	if days < 1 {
		days = 1
	}
	if days > 365 {
		days = 365
	}
	now := clock.Now()
	since := clock.Format(now.Add(-time.Duration(days) * 24 * time.Hour))
	last := pyjson.NewObject()
	count := pyjson.NewObject()
	var excludedList []string
	var excludedSet map[string]bool
	if opts.IgnoreMetaTags {
		excludedList, excludedSet = s.effectiveIgnoredActivityTagPrefixes(opts.IgnoredTagPrefixes)
	}
	filtered := opts.IgnoreMetaTags && len(excludedSet) > 0

	err := s.read(ctx, func(q sqlitedb.Querier) error {
		if !filtered {
			rows, err := sqlitedb.Query(ctx, q, `SELECT a.unit_id, MAX(a.at) last, SUM(CASE WHEN a.at >= ? THEN 1 ELSE 0 END) n
                FROM activity a JOIN units u ON u.id=a.unit_id
                WHERE u.archived=0 GROUP BY a.unit_id ORDER BY a.unit_id`, since)
			if err != nil {
				return err
			}
			for _, r := range rows {
				key := strconv.FormatInt(r.Int("unit_id"), 10)
				last.Set(key, r.Get("last"))
				if n := r.Int("n"); n > 0 {
					count.Set(key, n)
				}
			}
			return nil
		}

		rows, err := sqlitedb.Query(ctx, q, `SELECT a.unit_id, a.at, a.action, a.detail_json
                FROM activity a JOIN units u ON u.id=a.unit_id
                WHERE u.archived=0 ORDER BY a.unit_id, a.at`)
		if err != nil {
			return err
		}
		var curID int64 = -1
		var curLast string
		var curCount int64
		flush := func() {
			if curID < 0 || curLast == "" {
				return
			}
			key := strconv.FormatInt(curID, 10)
			last.Set(key, curLast)
			if curCount > 0 {
				count.Set(key, curCount)
			}
		}
		for _, r := range rows {
			uid := r.Int("unit_id")
			if uid != curID {
				flush()
				curID, curLast, curCount = uid, "", 0
			}
			if isIgnoredActivityRow(r.Str("action"), r.Str("detail_json"), excludedSet) {
				continue
			}
			at := r.Str("at")
			if at > curLast {
				curLast = at
			}
			if at >= since {
				curCount++
			}
		}
		flush()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return pyjson.NewObject(
		"now", clock.Format(now),
		"days", days,
		"filtered", filtered,
		"exclude_tag_prefixes", toAnyStrings(excludedList),
		"last", last,
		"count", count,
	), nil
}
