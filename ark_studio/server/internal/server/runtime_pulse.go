// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Runtime pulse aggregation (T-0237 / T-0238): lightweight, zero-SSH-blocking
// live telemetry for Home right-side widgets and Global MyBoard project cards.
// Combines in-memory Sessions.Brief(), cached GPU service overview/queue jobs,
// and Needs-you stage counts into a single compact `runtime_pulse` object.

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/gpu"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/store"
)

const (
	pulseStallAfter     = 8 * time.Minute
	pulseRingLimit      = 24
	pulseBucketCount    = 60
	pulseBucketSpan     = time.Minute
	pulseGPUProbeMaxAge = 25 * time.Second
)

type pulseWindowSpec struct {
	Label      string
	WindowMin  int64
	BucketMin  int64
	BucketCnt  int
	BucketSpan time.Duration
}

func parsePulseWindow(raw string) pulseWindowSpec {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "6h":
		return pulseWindowSpec{Label: "6h", WindowMin: 360, BucketMin: 5, BucketCnt: 72, BucketSpan: 5 * time.Minute}
	case "24h":
		return pulseWindowSpec{Label: "24h", WindowMin: 1440, BucketMin: 15, BucketCnt: 96, BucketSpan: 15 * time.Minute}
	case "3d":
		return pulseWindowSpec{Label: "3d", WindowMin: 4320, BucketMin: 60, BucketCnt: 72, BucketSpan: time.Hour}
	case "7d":
		return pulseWindowSpec{Label: "7d", WindowMin: 10080, BucketMin: 120, BucketCnt: 84, BucketSpan: 2 * time.Hour}
	case "30d":
		return pulseWindowSpec{Label: "30d", WindowMin: 43200, BucketMin: 360, BucketCnt: 120, BucketSpan: 6 * time.Hour}
	default:
		return pulseWindowSpec{Label: "1h", WindowMin: 60, BucketMin: 1, BucketCnt: 60, BucketSpan: time.Minute}
	}
}

type gpuSeriesPoint struct {
	At      string
	UtilPct int64
	MemPct  int64
	Running int64
	Queued  int64
}

var (
	gpuRingMu       sync.Mutex
	gpuRings        = map[string][]gpuSeriesPoint{} // projectID -> last N snapshots
	gpuWarmMu       sync.Mutex
	gpuWarmAtBy     = map[string]time.Time{} // project|scope -> last background warm probe
	gpuWarmInFlight = map[string]bool{}      // project|scope -> background probe currently running
)

func gpuWarmKey(projectID string, sc gpu.Scope) string {
	if sc.All {
		return projectID + "|*"
	}
	regs := make([]string, 0, len(sc.Registered))
	for _, r := range sc.Registered {
		if k := strings.ToLower(strings.TrimSpace(r)); k != "" {
			regs = append(regs, k)
		}
	}
	sort.Strings(regs)
	return projectID + "|" + strings.Join(regs, ",")
}

func (c *reqCtx) warmGPUProbeAsync(projectID string, sc gpu.Scope) {
	svc := c.app.gpu()
	if svc == nil || (!sc.All && len(sc.Registered) == 0) {
		return
	}
	key := gpuWarmKey(projectID, sc)
	now := clock.Now()
	gpuWarmMu.Lock()
	if gpuWarmInFlight[key] {
		gpuWarmMu.Unlock()
		return
	}
	if last, ok := gpuWarmAtBy[key]; ok && now.Sub(last) < pulseGPUProbeMaxAge {
		gpuWarmMu.Unlock()
		return
	}
	gpuWarmInFlight[key] = true
	gpuWarmAtBy[key] = now
	gpuWarmMu.Unlock()
	go func() {
		defer func() {
			_ = recover()
			gpuWarmMu.Lock()
			delete(gpuWarmInFlight, key)
			gpuWarmAtBy[key] = clock.Now()
			gpuWarmMu.Unlock()
		}()
		_, _ = svc.ProbeFor(sc, pyjson.NewObject("fresh", true), projectID)
	}()
}

func clampPctInt(v int64) int64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// summarizeGPUCommand extracts a concise, human-readable one-liner from a raw
// shell command string (stripping boilerplate like `cd ... &&`, `export ... &&`,
// `set -e`, etc.) so Home GPU rows tell the user what task is actually running.
func summarizeGPUCommand(cmd string) string {
	s := strings.TrimSpace(cmd)
	if s == "" {
		return ""
	}
	// Flatten newlines/tabs into single spaces.
	fields := strings.Fields(s)
	s = strings.Join(fields, " ")
	// Split chained commands on "&&" or ";" and pick the first meaningful payload.
	parts := strings.Split(s, "&&")
	chosen := ""
	for _, raw := range parts {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		// Skip pure setup boilerplate if another command follows.
		low := strings.ToLower(p)
		if strings.HasPrefix(low, "cd ") ||
			strings.HasPrefix(low, "export ") ||
			strings.HasPrefix(low, "set ") ||
			strings.HasPrefix(low, "source ") ||
			strings.HasPrefix(low, "conda activate ") ||
			strings.HasPrefix(low, "module load ") ||
			strings.HasPrefix(low, "mkdir ") {
			continue
		}
		chosen = p
		break
	}
	if chosen == "" {
		chosen = s
	}
	runes := []rune(chosen)
	if len(runes) > 72 {
		return strings.TrimSpace(string(runes[:71])) + "…"
	}
	return chosen
}

func int64SliceOf(v any) []int64 {
	arr, ok := v.([]any)
	if !ok || len(arr) == 0 {
		return nil
	}
	out := make([]int64, 0, len(arr))
	for _, item := range arr {
		switch n := item.(type) {
		case int64:
			out = append(out, n)
		case int:
			out = append(out, int64(n))
		case float64:
			out = append(out, int64(n))
		}
	}
	return out
}

func containsInt64(list []int64, target int64) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}

func recordGPURingPoint(projectID string, now time.Time, utilPct, memPct, running, queued int64) []any {
	gpuRingMu.Lock()
	defer gpuRingMu.Unlock()
	at := now.UTC().Truncate(time.Minute).Format(time.RFC3339)
	pts := gpuRings[projectID]
	pt := gpuSeriesPoint{At: at, UtilPct: utilPct, MemPct: memPct, Running: running, Queued: queued}
	if len(pts) > 0 && pts[len(pts)-1].At == at {
		pts[len(pts)-1] = pt
	} else {
		pts = append(pts, pt)
		if len(pts) > pulseRingLimit {
			pts = pts[len(pts)-pulseRingLimit:]
		}
	}
	gpuRings[projectID] = pts
	out := make([]any, 0, len(pts))
	for _, x := range pts {
		out = append(out, pyjson.NewObject("at", x.At, "util_pct", x.UtilPct, "mem_pct", x.MemPct,
			"running", x.Running, "queued", x.Queued))
	}
	return out
}

func int64Of(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	}
	return 0
}

type pulseNeedsDetail struct {
	approvalTotal, approvalUnread     int64
	acceptanceTotal, acceptanceUnread int64
	decisionTotal, decisionUnread     int64
	repliesTotal, repliesUnread       int64
	assignedTotal, assignedUnread     int64
	agentTotal, agentUnread           int64
	hasCardMetrics, hasAgentMetrics   bool
	proj                              *project.Project
	snap                              *boardSessionSnap
}

// projectWaitingSessionStates mirrors myboard.go's boardSessions logic so
// Home's "@ 智能体" pill and Agent Activity widget agree 100% with Needs You.
func (c *reqCtx) projectWaitingSessionStates(projectID, user string, now time.Time, snap *boardSessionSnap) map[string]string {
	states := map[string]string{}
	if c.app.Sessions == nil || projectID == "" {
		return states
	}
	auth := c.app.Auth() != nil
	seen, prefs, finishes, alerts := c.resolveBoardSessionSnap(user, snap)
	unseen := map[string]sessions.Finish{}
	for _, f := range filterFinishesByPrefs(unseenFinishes(finishes, projectID, user, auth, seen), prefs) {
		if finishWithin(f, now, boardSessionDays*24*time.Hour) {
			unseen[f.ID] = f
		}
	}
	for _, a := range alerts {
		if a.ProjectID != projectID {
			continue
		}
		if auth && !sameActor(a.Owner, user) {
			continue
		}
		if len(a.Approvals) > 0 {
			states[a.ID] = "approval"
		} else if f, ok := unseen[a.ID]; ok && f.Outcome != "" {
			states[a.ID] = f.Outcome
		}
	}
	return states
}

func pulseTelemetryLevel(v any, def string) string {
	s, ok := v.(string)
	if !ok {
		return def
	}
	s = strings.TrimSpace(s)
	switch s {
	case "rich", "process", "external", "none":
		return s
	default:
		return def
	}
}

func pulseStrVal(v any) string {
	s, ok := v.(string)
	if !ok {
		return ""
	}
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "", "none", "null", "nil", "undefined":
		return ""
	default:
		return s
	}
}

func pulseSessionProvider(s *pyjson.Object) string {
	if s == nil {
		return ""
	}
	for _, key := range []string{"platform", "provider", "agent"} {
		if v := pulseStrVal(s.Value(key)); v != "" {
			return v
		}
	}
	return ""
}

func (c *reqCtx) buildRuntimePulse(projectID string, gpuOv *pyjson.Object, needs []any, repliesCount, blocked, overdue int64) *pyjson.Object {
	return c.buildRuntimePulseWithDetail(projectID, gpuOv, needs, repliesCount, blocked, overdue, pulseNeedsDetail{})
}

func (c *reqCtx) buildRuntimePulseWithDetail(projectID string, gpuOv *pyjson.Object, needs []any, repliesCount, blocked, overdue int64, det pulseNeedsDetail) *pyjson.Object {
	now := clock.Now().UTC()
	user := c.actor()

	// 1. Needs breakdown by dual-stage review kind + decision + unread replies + assigned + agent.
	var approvalN, approvalU, acceptanceN, acceptanceU, decisionN, decisionU int64
	if det.hasCardMetrics {
		approvalN, approvalU = det.approvalTotal, det.approvalUnread
		acceptanceN, acceptanceU = det.acceptanceTotal, det.acceptanceUnread
		decisionN, decisionU = det.decisionTotal, det.decisionUnread
	} else {
		for _, raw := range needs {
			o, ok := raw.(*pyjson.Object)
			if !ok {
				continue
			}
			kind := pyjson.Str(o.Value("kind"))
			if kind == "decision" || pyjson.Str(o.Value("type")) == "decision" {
				decisionN++
				continue
			}
			if strings.EqualFold(pyjson.Str(o.Value("review_kind")), store.ReviewKindApproval) {
				approvalN++
			} else {
				acceptanceN++
			}
		}
		approvalU, acceptanceU, decisionU = approvalN, acceptanceN, decisionN
	}
	repliesN := repliesCount
	repliesU := repliesCount
	if det.hasCardMetrics {
		repliesN = det.repliesTotal
		repliesU = det.repliesUnread
	}
	assignedN := det.assignedTotal
	assignedU := det.assignedUnread

	// 2. Agents pulse & 60-min time-token monitoring buckets (root-session rollup).
	waitingStates := c.projectWaitingSessionStates(projectID, user, now, det.snap)
	sessList := c.projectSessionsFromSnap(projectID, det.snap)
	byID := make(map[string]*pyjson.Object, len(sessList))
	for _, s := range sessList {
		if sid := pyjson.Str(s.Value("id")); sid != "" {
			byID[sid] = s
		}
	}
	parentRef := func(s *pyjson.Object) string {
		for _, k := range []string{"parent_id", "side_chat_of", "forked_from"} {
			if v := strings.TrimSpace(pyjson.Str(s.Value(k))); v != "" {
				return v
			}
		}
		return ""
	}
	resolveRoot := func(sid string) string {
		cur := sid
		visited := map[string]int{cur: 0}
		path := []string{cur}
		for {
			s := byID[cur]
			if s == nil {
				return cur
			}
			p := parentRef(s)
			if p == "" || byID[p] == nil {
				return cur
			}
			if idx, seen := visited[p]; seen {
				best := path[idx]
				for _, id := range path[idx+1:] {
					if id < best {
						best = id
					}
				}
				return best
			}
			visited[p] = len(path)
			path = append(path, p)
			cur = p
		}
	}

	win := parsePulseWindow(c.query.First("pulse_window", ""))
	bucketCnt := win.BucketCnt
	bucketSpan := win.BucketSpan
	bucketStart := now.Truncate(bucketSpan).Add(-time.Duration(bucketCnt-1) * bucketSpan)
	type tokBucket struct {
		in, out, cache, total, events int64
	}
	buckets := make([]tokBucket, bucketCnt)

	type sessEval struct {
		obj               *pyjson.Object
		sid               string
		st                string
		lastStr           string
		lastT             time.Time
		nativeSubN        int64
		bgN               int64
		isRunning         bool
		isErrored         bool
		isWaitingApproval bool
		isWaiting         bool
		inTok             int64
		outTok            int64
		cacheTok          int64
		totTok            int64
		buckets           []tokBucket
	}
	type rootGroup struct {
		rootID               string
		root                 sessEval
		hasRoot              bool
		lastAt               string
		lastT                time.Time
		inTok                int64
		outTok               int64
		cacheTok             int64
		totTok               int64
		childSessions        int64
		childSessionsRunning int64
		nativeSubRunning     int64
		bgTasksRunning       int64
		descErrored          bool
		descWaiting          bool
		buckets              []tokBucket
	}

	groups := make(map[string]*rootGroup, len(sessList))
	rootOrder := make([]string, 0, len(sessList))
	var batchedTokBuckets map[string][]sessions.TokenBucket
	if c.app.Sessions != nil && len(sessList) > 1 {
		ids := make([]string, 0, len(sessList))
		for _, s := range sessList {
			if sid := pyjson.Str(s.Value("id")); sid != "" {
				ids = append(ids, sid)
			}
		}
		batchedTokBuckets = c.app.Sessions.SessionTokenBucketsBatch(ids, bucketStart, bucketSpan, bucketCnt)
	}
	for _, s := range sessList {
		sid := pyjson.Str(s.Value("id"))
		st := strings.ToLower(pyjson.Str(s.Value("status")))
		lastStr := pyjson.Str(s.Value("last_activity_at"))
		if lastStr == "" {
			lastStr = pyjson.Str(s.Value("created_at"))
		}
		lastT := store.ParseTime(lastStr)
		busy, _ := s.Value("busy").(*pyjson.Object)
		nativeSubN, bgN := int64(0), int64(0)
		if busy != nil {
			if busy.Has("native_subagents") {
				nativeSubN = int64Of(busy.Value("native_subagents"))
			} else {
				nativeSubN = int64Of(busy.Value("subagents"))
			}
			bgN = int64Of(busy.Value("background"))
		}
		// Brief() already runs displayStatus(): "running"/"starting"/"stopping" are
		// genuinely active turns; long-lived idle sessions between turns report "idle"
		// even when turn_state=="waiting", so never treat turn_state=="waiting" alone
		// as stuck/waiting on user.
		isRunning := st == "running" || st == "starting" || st == "stopping" || nativeSubN > 0 || bgN > 0
		alertState := waitingStates[sid]
		isRecentErr := (st == "error" || st == "failed") && !lastT.IsZero() && now.Sub(lastT) < 24*time.Hour
		isErrored := !isRunning && (alertState == "error" || (len(waitingStates) == 0 && isRecentErr))
		isWaitingApproval := alertState == "approval" || st == "waiting_approval"
		isWaiting := !isRunning && !isErrored && (isWaitingApproval || alertState == "waiting")

		var inTok, outTok, cacheTok, totTok int64
		if u, ok := s.Value("usage").(*pyjson.Object); ok && u != nil {
			inTok = int64Of(u.Value("input_tokens"))
			outTok = int64Of(u.Value("output_tokens"))
			cacheTok = int64Of(u.Value("cache_read_input_tokens"))
			if cacheTok == 0 {
				cacheTok = int64Of(u.Value("cached_input_tokens"))
			}
			totTok = int64Of(u.Value("total_tokens"))
			if totTok == 0 {
				totTok = inTok + outTok
			}
			if subTok := int64Of(u.Value("subagent_tokens")); subTok > 0 {
				subIn := (subTok * 3) / 4
				subOut := subTok - subIn
				inTok += subIn
				outTok += subOut
				totTok += subTok
			}
		}
		if totTok == 0 {
			if cnt, ok := s.Value("counts").(*pyjson.Object); ok && cnt != nil {
				if b := int64Of(cnt.Value("bytes")); b > 0 {
					est := b / 4
					inTok = (est * 3) / 4
					outTok = est - inTok
					totTok = est
				}
			}
		}

		sb := make([]tokBucket, bucketCnt)
		hasBucketData := false
		if c.app.Sessions != nil && sid != "" {
			var tb []sessions.TokenBucket
			if batchedTokBuckets != nil {
				tb = batchedTokBuckets[sid]
			} else {
				tb = c.app.Sessions.SessionTokenBuckets(sid, bucketStart, bucketSpan, bucketCnt)
			}
			for i := 0; i < len(tb) && i < bucketCnt; i++ {
				if tb[i].Total > 0 || tb[i].Events > 0 {
					hasBucketData = true
					bt := tb[i].Total
					if bt < tb[i].Input+tb[i].Output {
						bt = tb[i].Input + tb[i].Output
					}
					sb[i].in += tb[i].Input
					sb[i].out += tb[i].Output
					sb[i].cache += tb[i].CacheRead
					sb[i].total += bt
					sb[i].events += tb[i].Events
				}
			}
		}
		if !hasBucketData && !lastT.IsZero() && !lastT.Before(bucketStart) {
			idx := int(lastT.Sub(bucketStart) / bucketSpan)
			if idx >= 0 && idx < bucketCnt {
				bt := totTok
				if bt < inTok+outTok {
					bt = inTok + outTok
				}
				sb[idx].in += inTok
				sb[idx].out += outTok
				sb[idx].cache += cacheTok
				sb[idx].total += bt
				sb[idx].events++
			}
		}

		ev := sessEval{
			obj: s, sid: sid, st: st, lastStr: lastStr, lastT: lastT,
			nativeSubN: nativeSubN, bgN: bgN, isRunning: isRunning,
			isErrored: isErrored, isWaitingApproval: isWaitingApproval, isWaiting: isWaiting,
			inTok: inTok, outTok: outTok, cacheTok: cacheTok, totTok: totTok, buckets: sb,
		}
		rootID := resolveRoot(sid)
		g := groups[rootID]
		if g == nil {
			g = &rootGroup{rootID: rootID, buckets: make([]tokBucket, bucketCnt)}
			groups[rootID] = g
			rootOrder = append(rootOrder, rootID)
		}
		if sid == rootID {
			g.root = ev
			g.hasRoot = true
		} else {
			g.childSessions++
			if ev.isRunning {
				g.childSessionsRunning++
			}
			if ev.isErrored {
				g.descErrored = true
			}
			if ev.isWaiting || ev.isWaitingApproval {
				g.descWaiting = true
			}
		}
		g.inTok += ev.inTok
		g.outTok += ev.outTok
		g.cacheTok += ev.cacheTok
		g.totTok += ev.totTok
		g.nativeSubRunning += ev.nativeSubN
		g.bgTasksRunning += ev.bgN
		if g.lastAt == "" || (!ev.lastT.IsZero() && (g.lastT.IsZero() || ev.lastT.After(g.lastT))) || (ev.lastT.IsZero() && g.lastT.IsZero() && ev.lastStr > g.lastAt) {
			g.lastAt = ev.lastStr
			g.lastT = ev.lastT
		}
		for i := 0; i < bucketCnt; i++ {
			g.buckets[i].in += ev.buckets[i].in
			g.buckets[i].out += ev.buckets[i].out
			g.buckets[i].cache += ev.buckets[i].cache
			g.buckets[i].total += ev.buckets[i].total
			g.buckets[i].events += ev.buckets[i].events
			buckets[i].in += ev.buckets[i].in
			buckets[i].out += ev.buckets[i].out
			buckets[i].cache += ev.buckets[i].cache
			buckets[i].total += ev.buckets[i].total
			buckets[i].events += ev.buckets[i].events
		}
	}

	var agentsRunning, agentsWaiting, agentsErrored, agentsStalled, agentsSubRunning, agentsBgRunning int64
	type sessRank struct {
		obj                  *pyjson.Object
		priority             int
		at                   string
		stalled              bool
		tokens               int64
		tokens1h             int64
		state                string
		inTok                int64
		outTok               int64
		childSessions        int64
		childSessionsRunning int64
		subagentsRunning     int64
		bgTasksRunning       int64
		colorIndex           int64
		buckets              []tokBucket
	}
	ranked := make([]sessRank, 0, len(rootOrder))
	for _, rootID := range rootOrder {
		g := groups[rootID]
		if g == nil || !g.hasRoot {
			continue
		}
		subRunning := g.nativeSubRunning + g.childSessionsRunning
		agentsSubRunning += subRunning
		agentsBgRunning += g.bgTasksRunning
		anyRunning := g.root.isRunning || g.childSessionsRunning > 0
		anyErrored := g.root.isErrored || g.descErrored
		anyWaiting := g.root.isWaiting || g.descWaiting
		stalled := anyRunning && subRunning == 0 && g.bgTasksRunning == 0 && !g.lastT.IsZero() && now.Sub(g.lastT) >= pulseStallAfter

		itemState := "idle"
		prio := 4
		switch {
		case g.root.isWaitingApproval:
			agentsWaiting++
			itemState = "waiting"
			prio = 1
		case anyRunning:
			agentsRunning++
			itemState = "running"
			if stalled {
				agentsStalled++
			}
			prio = 2
		case anyErrored:
			agentsErrored++
			itemState = "error"
			prio = 0
		case anyWaiting:
			agentsWaiting++
			itemState = "waiting"
			prio = 1
		case g.root.st == "error" || g.root.st == "failed":
			itemState = "error"
			prio = 4
		case g.root.st == "done" || g.root.st == "completed" || g.root.st == "stopped" || g.root.st == "exited":
			itemState = "done"
			prio = 3
		default:
			prio = 3
		}

		var tok1h int64
		for i := 0; i < bucketCnt; i++ {
			bt := g.buckets[i].total
			if bt < g.buckets[i].in+g.buckets[i].out {
				bt = g.buckets[i].in + g.buckets[i].out
			}
			tok1h += bt
		}
		ranked = append(ranked, sessRank{
			obj: g.root.obj, priority: prio, at: g.lastAt, stalled: stalled,
			tokens: g.totTok, tokens1h: tok1h, state: itemState, inTok: g.inTok, outTok: g.outTok,
			childSessions: g.childSessions, childSessionsRunning: g.childSessionsRunning,
			subagentsRunning: subRunning, bgTasksRunning: g.bgTasksRunning, buckets: g.buckets,
		})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].priority != ranked[j].priority {
			return ranked[i].priority < ranked[j].priority
		}
		return ranked[i].at > ranked[j].at
	})
	for i := range ranked {
		ranked[i].colorIndex = int64(i % 8)
	}

	agentItems := make([]any, 0, min(8, len(ranked)))
	for i := 0; i < len(ranked) && i < 8; i++ {
		r := ranked[i]
		s := r.obj
		prov := pulseSessionProvider(s)
		agentItems = append(agentItems, pyjson.NewObject(
			"id", s.Value("id"),
			"title", s.Value("title"),
			"agent", s.Value("agent"),
			"provider", prov,
			"platform", pulseStrVal(s.Value("platform")),
			"model", pulseStrVal(s.Value("model")),
			"state", r.state,
			"status", s.Value("status"),
			"turn_state", s.Value("turn_state"),
			"task_ref", s.Value("task_ref"),
			"created_at", s.Value("created_at"),
			"last_at", r.at,
			"last_activity_at", r.at,
			"subagents", r.subagentsRunning,
			"subagents_running", r.subagentsRunning,
			"bg_tasks", r.bgTasksRunning,
			"bg_tasks_running", r.bgTasksRunning,
			"child_sessions", r.childSessions,
			"child_sessions_running", r.childSessionsRunning,
			"color_index", r.colorIndex,
			"tokens", r.tokens,
			"tokens_in", r.inTok,
			"tokens_out", r.outTok,
			"stalled", r.stalled,
			"session_type", s.Value("session_type"),
			"remote_worker", s.Value("remote_worker"),
		))
	}
	tokSeries := make([]any, 0, bucketCnt)
	for i, b := range buckets {
		at := bucketStart.Add(time.Duration(i) * bucketSpan).Format(time.RFC3339)
		tot := b.total
		if tot < b.in+b.out {
			tot = b.in + b.out
		}
		tokSeries = append(tokSeries, pyjson.NewObject(
			"at", at, "input", b.in, "output", b.out, "cache_read", b.cache,
			"total", tot, "events", b.events,
		))
	}
	// Per-session token curves: rank strictly by selected-window consumption
	// (all sessions: running + historical) so live sessions never crowd out
	// high-volume completed/stopped sessions (T-0588).
	curveCandidates := make([]int, 0, len(ranked))
	runningCurveN := 0
	for i := range ranked {
		isRun := ranked[i].state == "running"
		if isRun || ranked[i].tokens1h > 0 {
			curveCandidates = append(curveCandidates, i)
			if isRun {
				runningCurveN++
			}
		}
	}
	sort.SliceStable(curveCandidates, func(a, b int) bool {
		ia, ib := curveCandidates[a], curveCandidates[b]
		if ranked[ia].tokens1h != ranked[ib].tokens1h {
			return ranked[ia].tokens1h > ranked[ib].tokens1h
		}
		ra, rb := ranked[ia].state == "running", ranked[ib].state == "running"
		if ra != rb {
			return ra
		}
		if ranked[ia].tokens != ranked[ib].tokens {
			return ranked[ia].tokens > ranked[ib].tokens
		}
		return ia < ib
	})
	curveLimit := pulseTokenSessionLimit
	tokSessions := make([]any, 0, min(curveLimit, len(curveCandidates)))
	for k := 0; k < len(curveCandidates) && k < curveLimit; k++ {
		r := ranked[curveCandidates[k]]
		s := r.obj
		bVals := make([]any, bucketCnt)
		for i := 0; i < bucketCnt; i++ {
			bt := r.buckets[i].total
			if bt < r.buckets[i].in+r.buckets[i].out {
				bt = r.buckets[i].in + r.buckets[i].out
			}
			bVals[i] = bt
		}
		prov := pulseSessionProvider(s)
		pID, pName := projectID, ""
		if pObj, ok := s.Value("project").(*pyjson.Object); ok && pObj != nil {
			if v := pyjson.Str(pObj.Value("id")); v != "" {
				pID = v
			}
			pName = pyjson.Str(pObj.Value("name"))
		}
		tokSessions = append(tokSessions, pyjson.NewObject(
			"id", s.Value("id"),
			"title", s.Value("title"),
			"project_id", pID,
			"project_name", pName,
			"provider", prov,
			"platform", pulseStrVal(s.Value("platform")),
			"model", pulseStrVal(s.Value("model")),
			"state", r.state,
			"stalled", r.stalled,
			"child_sessions", r.childSessions,
			"total_tokens", r.tokens,
			"tokens_1h", r.tokens1h,
			"color_index", r.colorIndex,
			"buckets", bVals,
		))
	}
	agentsObj := pyjson.NewObject(
		"running", agentsRunning,
		"waiting", agentsWaiting,
		"errored", agentsErrored,
		"stalled", agentsStalled,
		"subagents_running", agentsSubRunning,
		"bg_tasks_running", agentsBgRunning,
		"total", int64(len(ranked)),
		"items", agentItems,
		"token_curve", pyjson.NewObject(
			"window_label", win.Label,
			"window_minutes", win.WindowMin,
			"bucket_min", win.BucketMin,
		),
	)
	agentNeedsN := int64(len(waitingStates))
	agentNeedsU := agentNeedsN
	if det.hasAgentMetrics {
		agentNeedsN = det.agentTotal
		agentNeedsU = det.agentUnread
	}
	needsTotal := approvalN + acceptanceN + decisionN + repliesN + assignedN + agentNeedsN
	needsUnread := approvalU + acceptanceU + decisionU + repliesU + assignedU + agentNeedsU
	needsBreakdown := pyjson.NewObject(
		"approval", approvalN,
		"approval_unread", approvalU,
		"acceptance", acceptanceN,
		"acceptance_unread", acceptanceU,
		"decision", decisionN,
		"decision_unread", decisionU,
		"replies", repliesU,
		"replies_unread", repliesU,
		"replies_total", repliesN,
		"agent", agentNeedsN,
		"agent_unread", agentNeedsU,
		"assigned", assignedN,
		"assigned_unread", assignedU,
		"blocked", blocked,
		"overdue", overdue,
		"unread", needsUnread,
		"total", needsTotal,
	)

	// 3. GPU queue & project-local load/slot pulse (strictly local / cached — zero SSH!).
	var gpuRunning, gpuQueued, gpuFailed int64
	gpuItems := []any{}
	type activeGPUJob struct {
		id         string
		server     string
		gpuIndices []int64
		label      string
		taskRef    string
	}
	activeByServer := map[string][]activeGPUJob{}

	// Lazy unit title resolver (single SQL lookup per unique task ref).
	proj := det.proj
	projLookedUp := proj != nil
	unitTitles := map[string]string{}
	resolveTaskTitle := func(ref string) string {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			return ""
		}
		if t, ok := unitTitles[ref]; ok {
			return t
		}
		if !projLookedUp {
			projLookedUp = true
			if p, err := c.projectByID(projectID); err == nil {
				proj = p
			}
		}
		title := ""
		if proj != nil && proj.Store != nil {
			if _, _, t, err := proj.Store.UnitBrief(c.ctx, ref); err == nil {
				title = strings.TrimSpace(t)
			}
		}
		unitTitles[ref] = title
		return title
	}

	if gpuOv != nil {
		if jc, ok := gpuOv.Value("jobs").(*pyjson.Object); ok {
			gpuRunning = int64Of(jc.Value("running")) + int64Of(jc.Value("starting"))
			gpuQueued = int64Of(jc.Value("queued")) + int64Of(jc.Value("pending"))
			gpuFailed = int64Of(jc.Value("failed")) + int64Of(jc.Value("error")) + int64Of(jc.Value("errored"))
		}
	}
	if c.app.gpu() != nil {
		if list, err := c.app.gpu().QueueListWithActive(projectID, 50); err == nil && list != nil {
			if jobs, ok := list.Value("jobs").([]any); ok {
				var runningObjs, queuedObjs []*pyjson.Object
				var qRun, qQue, qFail int64
				for _, raw := range jobs {
					j, ok := raw.(*pyjson.Object)
					if !ok {
						continue
					}
					st := strings.ToLower(pyjson.Str(j.Value("status")))
					if st == "" {
						st = strings.ToLower(pyjson.Str(j.Value("state")))
					}
					switch st {
					case "running", "starting":
						qRun++
						runningObjs = append(runningObjs, j)
					case "queued", "pending":
						qQue++
						queuedObjs = append(queuedObjs, j)
					case "failed", "error", "errored":
						qFail++ // counted in gpu.failed; never shown in gpu.items
					}
				}
				gpuRunning, gpuQueued, gpuFailed = qRun, qQue, qFail

				toJobItem := func(j *pyjson.Object, st string) *pyjson.Object {
					jobID := pyjson.Str(j.Value("id"))
					jobName := strings.TrimSpace(pyjson.Str(j.Value("job")))
					if jobName == "" {
						jobName = strings.TrimSpace(pyjson.Str(j.Value("name")))
					}
					taskRef := strings.TrimSpace(pyjson.Str(j.Value("task")))
					if taskRef == "" {
						taskRef = strings.TrimSpace(pyjson.Str(j.Value("task_ref")))
					}
					taskTitle := resolveTaskTitle(taskRef)
					cmdSummary := summarizeGPUCommand(pyjson.Str(j.Value("command")))
					gpuIndices := int64SliceOf(j.Value("gpu_indices"))
					gpuCnt := int64Of(j.Value("gpu_count"))
					if gpuCnt == 0 {
						gpuCnt = int64Of(j.Value("gpus"))
					}
					if gpuCnt == 0 && len(gpuIndices) > 0 {
						gpuCnt = int64(len(gpuIndices))
					}
					srvName := strings.TrimSpace(pyjson.Str(j.Value("server")))
					updAt := j.Value("started_at")
					if !pyjson.Truthy(updAt) {
						updAt = j.Value("updated_at")
					}
					if !pyjson.Truthy(updAt) {
						updAt = j.Value("created_at")
					}
					idxAny := make([]any, 0, len(gpuIndices))
					for _, gi := range gpuIndices {
						idxAny = append(idxAny, gi)
					}
					label := taskTitle
					if label == "" {
						label = jobName
					}
					if label == "" {
						label = taskRef
					}
					if label == "" {
						label = cmdSummary
					}
					if st == "running" || st == "starting" {
						if srvKey := strings.ToLower(srvName); srvKey != "" {
							activeByServer[srvKey] = append(activeByServer[srvKey], activeGPUJob{
								id: jobID, server: srvName, gpuIndices: gpuIndices, label: label, taskRef: taskRef,
							})
						}
					}
					return pyjson.NewObject(
						"id", jobID,
						"name", jobName,
						"task_ref", taskRef,
						"task_title", taskTitle,
						"command_summary", cmdSummary,
						"server", srvName,
						"server_name", srvName,
						"status", st,
						"gpus", gpuCnt,
						"gpu_count", gpuCnt,
						"gpu_indices", idxAny,
						"cpu_cores", int64Of(j.Value("cpu_cores")),
						"execution_mode", pulseStrVal(j.Value("execution_mode")),
						"group_id", pulseStrVal(j.Value("group_id")),
						"backend", pulseStrVal(j.Value("backend")),
						"external_id", pulseStrVal(j.Value("external_id")),
						"external_state", pulseStrVal(j.Value("external_state")),
						"telemetry_level", pulseTelemetryLevel(j.Value("telemetry_level"), ""),
						"owner", j.Value("owner"),
						"pid", j.Value("pid"),
						"started_at", j.Value("started_at"),
						"created_at", j.Value("created_at"),
						"updated_at", updAt,
					)
				}
				// Always record active jobs for GPU ownership attribution, and emit
				// running + queued jobs (running first, then queued) in gpuItems.
				for _, j := range runningObjs {
					st := strings.ToLower(pyjson.Str(j.Value("status")))
					if st == "" {
						st = "running"
					}
					item := toJobItem(j, st)
					if len(gpuItems) < 6 {
						gpuItems = append(gpuItems, item)
					}
				}
				for _, j := range queuedObjs {
					if len(gpuItems) >= 6 {
						break
					}
					st := strings.ToLower(pyjson.Str(j.Value("status")))
					if st == "" {
						st = "queued"
					}
					gpuItems = append(gpuItems, toJobItem(j, st))
				}
			}
		}
	}

	// Project-local GPU scope: strictly show only servers registered to this project!
	var gpuScope gpu.Scope
	var scopeOK bool
	if proj != nil {
		if sc, err := c.gpuScope(proj); err == nil {
			gpuScope, scopeOK = sc, true
		}
	} else if sc, err := c.gpuScopeByID(projectID); err == nil {
		gpuScope, scopeOK = sc, true
	}

	var freeGPUs, totalGPUs any
	var utilSum, ownUtilSum, memSum, ownMemSum, gpuCount, freeCount, oursGPUs, occupiedServers int64
	type rankedServer struct {
		obj        *pyjson.Object
		occupiedUs bool
		ok         bool
		origIdx    int
	}
	var rankedServers []rankedServer
	var probeAt any
	if gpuOv != nil {
		freeGPUs = gpuOv.Value("free_gpus")
		totalGPUs = gpuOv.Value("gpus")
		probeAt = gpuOv.Value("probed_at")
	}
	if c.app.gpu() != nil && scopeOK {
		probe := c.app.gpu().LastProbeFor(gpuScope)
		if probe != nil {
			if pa := probe.Value("probed_at"); pyjson.Truthy(pa) && probeAt == nil {
				probeAt = pa
			}
			if srvs, ok := probe.Value("servers").([]any); ok {
				for srvIdx, raw := range srvs {
					sv, ok := raw.(*pyjson.Object)
					if !ok {
						continue
					}
					srvName := pyjson.Str(sv.Value("server"))
					if srvName == "" {
						srvName = pyjson.Str(sv.Value("name"))
					}
					if srvName == "" {
						srvName = pyjson.Str(sv.Value("id"))
					}
					// Strictly enforce project-local scope (never mix in global servers).
					if !gpuScope.Allows(srvName) {
						continue
					}
					sysObj, _ := sv.Value("system").(*pyjson.Object)
					var procs []any
					procUtilAvail := false
					if sysObj != nil {
						procs, _ = sysObj.Value("processes").([]any)
						procUtilAvail = pyjson.Truthy(sysObj.Value("process_util_available"))
					}
					srvJobs := activeByServer[strings.ToLower(strings.TrimSpace(srvName))]

					slots := []any{}
					var srvFree, srvTotal, srvOurs, srvUtilSum, srvOwnUtilSum, srvMemSum, srvOwnMemSum int64
					if gs, ok := sv.Value("gpus").([]any); ok {
						for _, graw := range gs {
							g, ok := graw.(*pyjson.Object)
							if !ok {
								continue
							}
							gpuIdx := int64Of(g.Value("index"))
							util := clampPctInt(int64Of(g.Value("utilization_pct")))
							if util == 0 {
								util = clampPctInt(int64Of(g.Value("utilization")))
							}
							if util == 0 {
								util = clampPctInt(int64Of(g.Value("util")))
							}
							memUsed := int64Of(g.Value("memory_used_mb"))
							if memUsed == 0 {
								memUsed = int64Of(g.Value("memory_used"))
							}
							memTot := int64Of(g.Value("memory_total_mb"))
							if memTot == 0 {
								memTot = int64Of(g.Value("memory_total"))
							}
							totalMemPct := int64(0)
							if memTot > 0 {
								totalMemPct = clampPctInt(int64(math.Round(float64(memUsed) * 100.0 / float64(memTot))))
							} else if occ := int64Of(g.Value("occupancy_pct")); occ > 0 {
								totalMemPct = clampPctInt(occ)
							}

							// Per-GPU ownership mirroring gpu-model.js gpuOwnership().
							jobByID := map[string]activeGPUJob{}
							for _, aj := range srvJobs {
								if containsInt64(aj.gpuIndices, gpuIdx) {
									jobByID[aj.id] = aj
								}
							}
							var ownMemMb int64
							var ownSMSum int64
							allSMMeasured := true
							ownedProcCount := 0
							ownedJobIDs := map[string]bool{}
							for _, praw := range procs {
								pr, ok := praw.(*pyjson.Object)
								if !ok {
									continue
								}
								if int64Of(pr.Value("gpu_index")) != gpuIdx {
									continue
								}
								jid := pyjson.Str(pr.Value("job_id"))
								if jid == "" {
									continue
								}
								if _, ok := jobByID[jid]; !ok {
									continue
								}
								ownedProcCount++
								ownedJobIDs[jid] = true
								if pr.Value("memory_mb") != nil {
									ownMemMb += int64Of(pr.Value("memory_mb"))
								}
								if pr.Value("sm_pct") == nil {
									allSMMeasured = false
								} else {
									ownSMSum += int64Of(pr.Value("sm_pct"))
								}
							}
							var ownUtilPct int64
							utilEstimated := false
							if procUtilAvail && ownedProcCount > 0 && allSMMeasured {
								ownUtilPct = clampPctInt(ownSMSum)
							} else if ownedProcCount > 0 {
								utilEstimated = true
								if memUsed > 0 {
									ratio := float64(ownMemMb) / float64(memUsed)
									if ratio > 1 {
										ratio = 1
									}
									ownUtilPct = clampPctInt(int64(math.Round(float64(util) * ratio)))
								}
							}
							ownMemPct := int64(0)
							if memTot > 0 && ownMemMb > 0 {
								ownMemPct = clampPctInt(int64(math.Round(float64(ownMemMb) * 100.0 / float64(memTot))))
							}
							totalUtilPct := util
							if ownUtilPct > totalUtilPct {
								totalUtilPct = ownUtilPct
							}
							if ownMemPct > totalMemPct {
								totalMemPct = ownMemPct
							}

							taskLabels := []any{}
							seenLabel := map[string]bool{}
							addTaskLabel := func(lbl string) {
								lbl = strings.TrimSpace(lbl)
								if lbl != "" && !seenLabel[lbl] {
									seenLabel[lbl] = true
									taskLabels = append(taskLabels, lbl)
								}
							}
							for jid := range ownedJobIDs {
								addTaskLabel(jobByID[jid].label)
							}
							if len(taskLabels) == 0 && len(jobByID) > 0 {
								for _, aj := range srvJobs {
									if _, ok := jobByID[aj.id]; ok {
										addTaskLabel(aj.label)
									}
								}
							}
							isOurs := ownedProcCount > 0 || len(jobByID) > 0
							if isOurs {
								srvOurs++
								oursGPUs++
							}

							utilSum += totalUtilPct
							ownUtilSum += ownUtilPct
							memSum += totalMemPct
							ownMemSum += ownMemPct
							srvUtilSum += totalUtilPct
							srvOwnUtilSum += ownUtilPct
							srvMemSum += totalMemPct
							srvOwnMemSum += ownMemPct
							gpuCount++
							srvTotal++
							isFree := !isOurs && totalUtilPct < 15 && totalMemPct < 20
							state := "free"
							if isOurs {
								state = "ours"
							} else if totalUtilPct >= 75 || totalMemPct >= 75 {
								state = "busy"
							} else if !isFree {
								state = "active"
							} else {
								srvFree++
								freeCount++
							}
							slots = append(slots, pyjson.NewObject(
								"index", gpuIdx,
								"state", state,
								"free", isFree,
								"ours", isOurs,
								"util_pct", totalUtilPct,
								"own_util_pct", ownUtilPct,
								"util_estimated", utilEstimated,
								"mem_pct", totalMemPct,
								"own_mem_pct", ownMemPct,
								"mem_used_mb", memUsed,
								"mem_total_mb", memTot,
								"own_mem_mb", ownMemMb,
								"name", g.Value("name"),
								"tasks", taskLabels,
							))
						}
					}
					srvAvgUtil, srvAvgOwnUtil, srvAvgMem, srvAvgOwnMem := int64(0), int64(0), int64(0), int64(0)
					if srvTotal > 0 {
						srvAvgUtil = srvUtilSum / srvTotal
						srvAvgOwnUtil = srvOwnUtilSum / srvTotal
						srvAvgMem = srvMemSum / srvTotal
						srvAvgOwnMem = srvOwnMemSum / srvTotal
					}
					srvBackend := pulseStrVal(sv.Value("backend"))
					if srvBackend == "" {
						srvBackend = "ssh_gpu"
					}
					srvTelemetry := pulseTelemetryLevel(sv.Value("telemetry_level"), "rich")
					srvNonGPUActive := false
					for _, aj := range srvJobs {
						if len(aj.gpuIndices) == 0 || srvTelemetry != "rich" || srvTotal == 0 {
							srvNonGPUActive = true
							break
						}
					}
					srvOccupied := srvOurs > 0 || srvNonGPUActive
					if srvOccupied {
						occupiedServers++
					}
					srvObj := pyjson.NewObject(
						"id", srvName,
						"name", srvName,
						"ok", sv.Value("ok"),
						"error", sv.Value("error"),
						"backend", srvBackend,
						"telemetry_level", srvTelemetry,
						"occupied_by_us", srvOccupied,
						"ours_gpus", srvOurs,
						"free_gpus", srvFree,
						"total_gpus", srvTotal,
						"avg_util_pct", srvAvgUtil,
						"own_util_pct", srvAvgOwnUtil,
						"avg_mem_pct", srvAvgMem,
						"own_mem_pct", srvAvgOwnMem,
						"slots", slots,
						"gpus", slots,
					)
					if note := pulseStrVal(sv.Value("telemetry_note")); note != "" {
						srvObj.Set("telemetry_note", note)
					}
					rankedServers = append(rankedServers, rankedServer{
						occupiedUs: srvOccupied,
						ok:         pyjson.Truthy(sv.Value("ok")),
						origIdx:    srvIdx,
						obj:        srvObj,
					})
				}
			}
		}
		// Warm or refresh project-scoped probe asynchronously whenever any server
		// in this project's scope is missing from cache or older than 25s.
		if gpuOv != nil && gpuOv.Value("configured") == true && gpuOv.Value("enabled") == true && int64Of(gpuOv.Value("servers")) > 0 {
			if len(rankedServers) == 0 || c.app.gpu().NeedsProbeRefresh(gpuScope, pulseGPUProbeMaxAge) {
				c.warmGPUProbeAsync(projectID, gpuScope)
			}
		}
		if gpuCount > 0 {
			freeGPUs = freeCount
			totalGPUs = gpuCount
		} else if len(rankedServers) == 0 {
			// Do not report global counts from another project when this project has no scoped probe data.
			if gpuOv != nil && int64Of(gpuOv.Value("servers")) == 0 {
				freeGPUs = nil
				totalGPUs = nil
			}
		}
	}
	sort.SliceStable(rankedServers, func(i, j int) bool {
		if rankedServers[i].occupiedUs != rankedServers[j].occupiedUs {
			return rankedServers[i].occupiedUs
		}
		if rankedServers[i].ok != rankedServers[j].ok {
			return rankedServers[i].ok
		}
		return rankedServers[i].origIdx < rankedServers[j].origIdx
	})
	serverSlots := make([]any, 0, len(rankedServers))
	for _, rs := range rankedServers {
		serverSlots = append(serverSlots, rs.obj)
	}

	avgUtil, ownAvgUtil, avgMem, ownAvgMem := int64(0), int64(0), int64(0), int64(0)
	if gpuCount > 0 {
		avgUtil = utilSum / gpuCount
		ownAvgUtil = ownUtilSum / gpuCount
		avgMem = memSum / gpuCount
		ownAvgMem = ownMemSum / gpuCount
	}
	gpuSeries := recordGPURingPoint(projectID, now, avgUtil, avgMem, gpuRunning, gpuQueued)
	gpuObj := pyjson.NewObject(
		"configured", gpuOv != nil && gpuOv.Value("configured") == true,
		"enabled", gpuOv != nil && gpuOv.Value("enabled") == true,
		"queue_enabled", gpuOv != nil && gpuOv.Value("queue_enabled") == true,
		"scoped_servers", int64(len(serverSlots)),
		"occupied_servers", occupiedServers,
		"ours_gpus", oursGPUs,
		"running", gpuRunning,
		"queued", gpuQueued,
		"failed", gpuFailed,
		"free_gpus", freeGPUs,
		"total_gpus", totalGPUs,
		"probed_at", probeAt,
		"avg_util_pct", avgUtil,
		"own_util_pct", ownAvgUtil,
		"avg_mem_pct", avgMem,
		"own_mem_pct", ownAvgMem,
		"servers", serverSlots,
		"items", gpuItems,
	)

	// 4. Project devices & remote workers (strictly project-local, zero SSH!).
	devicesObj := c.buildDevicesPulse(projectID, proj)

	// 5. Overall project health level.
	health, reason := "idle", "idle"
	switch {
	case agentsErrored > 0 || gpuFailed > 0 || blocked > 0 || overdue > 0 || agentsStalled > 0:
		health = "alert"
		switch {
		case agentsErrored > 0:
			reason = "agent_error"
		case gpuFailed > 0:
			reason = "gpu_failed"
		case agentsStalled > 0:
			reason = "agent_stalled"
		case blocked > 0:
			reason = "blocked"
		default:
			reason = "overdue"
		}
	case needsUnread > 0 || agentsWaiting > 0 || gpuQueued > 0:
		health = "attention"
		if agentsWaiting > 0 {
			reason = "agent_waiting"
		} else if approvalU+acceptanceU+decisionU > 0 {
			reason = "needs_you"
		} else if repliesU > 0 {
			reason = "replies"
		} else if gpuQueued > 0 {
			reason = "gpu_queued"
		} else {
			reason = "needs_you"
		}
	case agentsRunning > 0 || gpuRunning > 0:
		health = "healthy"
		reason = "running"
	}

	return pyjson.NewObject(
		"health", health,
		"health_reason", reason,
		"generated_at", store.MarkTimeOf(now),
		"needs_breakdown", needsBreakdown,
		"agents", agentsObj,
		"token_series", pyjson.NewObject(
			"window_label", win.Label,
			"window_minutes", win.WindowMin,
			"window_min", win.WindowMin,
			"bucket_min", win.BucketMin,
			"session_count", int64(len(curveCandidates)),
			"running_count", int64(runningCurveN),
			"buckets", tokSeries,
			"sessions", tokSessions,
		),
		"gpu", gpuObj,
		"gpu_series", pyjson.NewObject("window_min", int64(60), "buckets", gpuSeries),
		"devices", devicesObj,
	)
}

func (c *reqCtx) buildDevicesPulse(projectID string, proj *project.Project) *pyjson.Object {
	var onlineN, staleN, offlineN, unknownN, workerN int64
	type devRank struct {
		obj      *pyjson.Object
		priority int
		label    string
	}
	var ranked []devRank
	seenIDs := map[string]bool{}
	aliases := c.userDeviceAliases()

	// 1) Live remote computer workers (T-0247 / D-0104) connected over WSS.
	if c.app.Workers != nil {
		owner := c.workerOwner()
		for _, w := range c.app.Workers.ListWorkers(owner) {
			id := "worker:" + w.ID
			if seenIDs[id] {
				continue
			}
			seenIDs[id] = true
			workerN++
			state := "online"
			if !w.Online {
				state = "offline"
				offlineN++
			} else {
				onlineN++
			}
			defaultLabel := strings.TrimSpace(w.Name)
			if defaultLabel == "" {
				defaultLabel = strings.TrimSpace(w.RootName)
			}
			if defaultLabel == "" {
				defaultLabel = w.ID
			}
			alias := aliases[id]
			label := defaultLabel
			if alias != "" {
				label = alias
			}
			metaParts := []string{}
			if w.OS != "" {
				osStr := w.OS
				if w.Arch != "" {
					osStr += "/" + w.Arch
				}
				metaParts = append(metaParts, osStr)
			}
			if w.RootName != "" && w.RootName != defaultLabel {
				metaParts = append(metaParts, w.RootName)
			}
			lastAt := w.LastSyncAt
			if lastAt == "" {
				lastAt = w.ConnectedAt
			}
			prio := 0
			if state != "online" {
				prio = 4
			}
			ranked = append(ranked, devRank{
				priority: prio,
				label:    label,
				obj: pyjson.NewObject(
					"id", id,
					"label", label,
					"default_label", defaultLabel,
					"alias", alias,
					"kind", "worker",
					"state", state,
					"scope", "personal",
					"owner", owner,
					"running_jobs", int64(w.ActiveJobs),
					"os", w.OS,
					"arch", w.Arch,
					"last_seen_at", lastAt,
					"reason", strings.Join(metaParts, " · "),
				),
			})
		}
	}

	// 2) Project resources graph devices (same source of truth as Execute > Resources).
	if proj == nil && projectID != "" {
		if p, err := c.projectByID(projectID); err == nil {
			proj = p
		}
	}
	if proj != nil {
		if g, err := c.resourcesHandlers().GraphFor(c, proj); err == nil && g != nil {
			if devs, ok := g.Value("devices").([]any); ok {
				for _, raw := range devs {
					d, ok := raw.(*pyjson.Object)
					if !ok {
						continue
					}
					kind := strings.ToLower(pyjson.Str(d.Value("kind")))
					// Host-focused device summary: exclude synthetic groups, external
					// git hosts, and GPU-only compute cards (covered in the GPU widget).
					if kind == "group" || kind == "git-host" || kind == "gpu-server" {
						continue
					}
					id := pyjson.Str(d.Value("id"))
					if id == "" || seenIDs[id] {
						continue
					}
					seenIDs[id] = true
					stObj, _ := d.Value("status").(*pyjson.Object)
					state := "unknown"
					reason := ""
					var seenAt any
					if stObj != nil {
						if s := strings.ToLower(pyjson.Str(stObj.Value("state"))); s != "" {
							state = s
						}
						reason = pyjson.Str(stObj.Value("reason"))
						seenAt = stObj.Value("at")
					}
					prio := 5
					switch state {
					case "online":
						onlineN++
						switch kind {
						case "ark":
							prio = 1
						case "host":
							prio = 2
						case "phone":
							prio = 3
						default:
							prio = 4
						}
					case "stale":
						staleN++
						prio = 5
					case "offline":
						offlineN++
						prio = 6
					default:
						unknownN++
						prio = 7
					}
					var cpuPct, ramPct, diskPct, load1, platform any
					if m, ok := d.Value("metrics").(*pyjson.Object); ok && m != nil {
						cpuPct = m.Value("cpu_pct")
						diskPct = m.Value("disk_pct")
						load1 = m.Value("load1")
						platform = m.Value("platform")
						if memUsed := int64Of(m.Value("mem_used_mb")); memUsed > 0 {
							if memTot := int64Of(m.Value("mem_total_mb")); memTot > 0 {
								ramPct = clampPctInt((memUsed * 100) / memTot)
							}
						}
					}
					ownerName := ""
					if ow, ok := d.Value("owner").(*pyjson.Object); ok && ow != nil {
						ownerName = strings.TrimSpace(pyjson.Str(ow.Value("display_name")))
						if ownerName == "" {
							ownerName = strings.TrimSpace(pyjson.Str(ow.Value("username")))
						}
					} else if s := strings.TrimSpace(pyjson.Str(d.Value("owner"))); s != "" {
						ownerName = s
					}
					defaultLabel := strings.TrimSpace(pyjson.Str(d.Value("label")))
					if defaultLabel == "" {
						defaultLabel = id
					}
					alias := aliases[id]
					label := defaultLabel
					if alias != "" {
						label = alias
					}
					ranked = append(ranked, devRank{
						priority: prio,
						label:    label,
						obj: pyjson.NewObject(
							"id", id,
							"label", label,
							"default_label", defaultLabel,
							"alias", alias,
							"kind", kind,
							"state", state,
							"scope", d.Value("scope"),
							"owner", ownerName,
							"reason", reason,
							"cpu_pct", cpuPct,
							"ram_pct", ramPct,
							"disk_pct", diskPct,
							"load1", load1,
							"platform", platform,
							"last_seen_at", seenAt,
						),
					})
				}
			}
		}
	}

	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].priority != ranked[j].priority {
			return ranked[i].priority < ranked[j].priority
		}
		return strings.ToLower(ranked[i].label) < strings.ToLower(ranked[j].label)
	})
	items := make([]any, 0, min(12, len(ranked)))
	for i := 0; i < len(ranked) && i < 12; i++ {
		items = append(items, ranked[i].obj)
	}
	return pyjson.NewObject(
		"online", onlineN,
		"stale", staleN,
		"offline", offlineN,
		"unknown", unknownN,
		"workers", workerN,
		"total", int64(len(ranked)),
		"aliases", deviceAliasesPyObj(aliases),
		"items", items,
	)
}

func (c *reqCtx) projectRuntimePulse(p *project.Project, ov, gpuOv *pyjson.Object) *pyjson.Object {
	var needs []any
	if p != nil && p.Store != nil {
		if pp, err := p.Store.ProjectPayload(c.ctx); err == nil && pp != nil {
			needs, _ = pp.Value("needs_you").([]any)
		}
	}
	var blocked, overdue int64
	if ov != nil {
		if kpis, ok := ov.Value("kpis").(*pyjson.Object); ok {
			if b, ok := kpis.Value("blocked").(*pyjson.Object); ok {
				blocked = int64Of(b.Value("now"))
			}
			if o, ok := kpis.Value("overdue").(*pyjson.Object); ok {
				overdue = int64Of(o.Value("now"))
			}
		}
	}
	det := pulseNeedsDetail{proj: p}
	var repliesN int64
	if p != nil {
		if e, ok := c.app.needsFor(c.ctx, p.Path); ok {
			user := c.actor()
			auth := c.app.Auth() != nil
			var rawSeen store.NeedsSeen
			var viewer store.NeedsSeen
			if c.app.Org != nil && user != "" {
				if seenAll, err := c.app.Org.ReviewSeen(c.ctx, user); err == nil {
					rawSeen = seenAll[p.ID()]
					others := c.app.Org.HighlightOthers(c.ctx, user)
					viewer = org.Viewer(seenAll, p.ID(), user, others)
				}
			}
			unread := store.NeedsSeen{Items: rawSeen.Items}
			listed := map[string]bool{}
			if c.mayWriteTo(p) {
				for _, card := range e.cards {
					if card.Ref != "" {
						listed[card.Ref] = true
					}
					isNew := false
					for _, m := range card.Items {
						if viewer.Pending(m) && !(auth && ownOrElsewhere(card.Kind, m, user)) {
							isNew = true
							break
						}
					}
					if card.Kind == "decision" || card.RefType == "decision" {
						det.decisionTotal++
						if isNew {
							det.decisionUnread++
						}
						continue
					}
					if strings.EqualFold(card.ReviewKind, store.ReviewKindApproval) {
						det.approvalTotal++
						if isNew {
							det.approvalUnread++
						}
					} else {
						det.acceptanceTotal++
						if isNew {
							det.acceptanceUnread++
						}
					}
				}
			}
			// Assigned: count per deduplicated unit (matching home-center-model.js & myboard.go).
			for _, card := range store.AssignedTo(e.assigned, user, rawSeen) {
				for _, u := range card.Units {
					if u.UID == "" || listed[u.UID] {
						continue
					}
					listed[u.UID] = true
					det.assignedTotal++
					if unread.ItemNew(store.NeedsMark{Key: u.Key(), Since: u.Since}) {
						det.assignedUnread++
					}
				}
			}
			// Replies: Needs You only lists unread replies (project_reviews.go:newReplies).
			repFresh, _ := newReplies(e.replies, user, rawSeen)
			det.repliesUnread = int64(repFresh)
			det.repliesTotal = int64(repFresh)
			repliesN = det.repliesUnread
			det.hasCardMetrics = true
		}
	}
	return c.buildRuntimePulseWithDetail(p.ID(), gpuOv, needs, repliesN, blocked, overdue, det)
}

// bootstrapGlobalETag computes a compact ETag over the cross-project static
// fields in bootstrap() so POST /api/projects/open can elide them on switch.
func bootstrapGlobalETag(payload *pyjson.Object) string {
	g := pyjson.NewObject(
		"users", payload.Value("users"),
		"vocabulary", payload.Value("vocabulary"),
		"palette_presets", payload.Value("palette_presets"),
		"org", payload.Value("org"),
		"profile", payload.Value("profile"),
	)
	if srv, ok := payload.Value("server").(*pyjson.Object); ok {
		g.Set("hosts", srv.Value("hosts"))
	}
	sum := sha256.Sum256(pyjson.Dumps(g))
	return "g-" + hex.EncodeToString(sum[:8])
}
