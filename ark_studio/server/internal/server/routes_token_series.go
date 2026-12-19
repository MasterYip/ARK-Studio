// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Lightweight read-only Token time-series endpoint (T-0588 / T-0589):
//
//   GET /api/runtime/token-series[?project=<id|all>][&pulse_window=<win>][&windows=6h,24h,3d,7d]
//
// Skips SQLite graph/KPI queries, needsFor, ReviewSeen, GPU probing, and device
// topology so switching curve windows (or pre-fetching all 4 scopes in one RTT)
// returns in milliseconds while counting ALL sessions (running + historical)
// that consumed tokens in the selected window.

import (
	"sort"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/mobile"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/store"
)

const (
	runtimeTokenSeriesPath       = "/api/runtime/token-series"
	pulseTokenSessionLimit       = 24
	allProjectsTokenSessionLimit = 32
	maxBatchTokenWindows         = 6
)

var runtimeTokenSeriesGoOnly = []PortedRoute{
	{"goonly:exact:" + runtimeTokenSeriesPath, "GET,HEAD"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, runtimeTokenSeriesGoOnly...) }

type tokenSeriesBucketAcc struct {
	in, out, cache, total, events int64
}

// getRuntimeTokenSeries answers GET /api/runtime/token-series.
func (c *reqCtx) getRuntimeTokenSeries() error {
	user := c.actor()
	auth := c.app.Auth() != nil
	if auth && user == "" {
		return apiErr(401, "Sign in with the ARK account to continue.", "AUTH_REQUIRED")
	}

	rawProj := strings.TrimSpace(c.query.First("project", ""))
	allowed := map[string]string{} // projectID -> projectName
	scope := "project"
	respProj := rawProj

	if strings.EqualFold(rawProj, "all") || rawProj == "*" {
		projects, sc, err := c.notifyProjects()
		if err != nil {
			return err
		}
		scope = sc
		respProj = "all"
		for _, p := range projects {
			allowed[p.id] = p.name
		}
	} else if rawProj != "" {
		listed, err := c.visibleProjects()
		if err != nil {
			return err
		}
		var desktopOnly string
		if s := c.mobileSession; s != nil {
			if r := c.app.Mobile.PairingFor(s); r != nil && r.Source == mobile.SourceDesktop {
				desktopOnly = s.ProjectID
			}
		}
		for _, raw := range listed {
			o, ok := raw.(*pyjson.Object)
			if !ok {
				continue
			}
			id := pyjson.Str(o.Value("id"))
			if id == rawProj && (desktopOnly == "" || desktopOnly == id) {
				allowed[id] = pyjson.Str(o.Value("name"))
				break
			}
		}
		if len(allowed) == 0 {
			return apiErr(404, "Project not found or not shared with you.", "PROJECT_NOT_FOUND")
		}
	} else {
		p, err := c.require("read")
		if err != nil {
			return err
		}
		allowed[p.ID()] = p.Name()
		respProj = p.ID()
	}

	rawWindows := strings.TrimSpace(c.query.First("windows", ""))
	rawSingle := strings.TrimSpace(c.query.First("pulse_window", ""))
	var winSpecs []pulseWindowSpec
	seenWin := map[string]bool{}
	multiMode := rawWindows != ""
	if multiMode {
		for _, part := range strings.Split(rawWindows, ",") {
			p := strings.TrimSpace(part)
			if p == "" {
				continue
			}
			w := parsePulseWindow(p)
			if !seenWin[w.Label] {
				seenWin[w.Label] = true
				winSpecs = append(winSpecs, w)
				if len(winSpecs) >= maxBatchTokenWindows {
					break
				}
			}
		}
	}
	var primaryWin pulseWindowSpec
	hasPrimary := !multiMode || rawSingle != ""
	if hasPrimary {
		primaryWin = parsePulseWindow(rawSingle)
		if !seenWin[primaryWin.Label] {
			seenWin[primaryWin.Label] = true
			winSpecs = append(winSpecs, primaryWin)
		}
	}
	if len(winSpecs) == 0 {
		primaryWin = parsePulseWindow("1h")
		winSpecs = []pulseWindowSpec{primaryWin}
		hasPrimary = true
	}

	now := clock.Now().UTC()
	limit := pulseTokenSessionLimit
	if respProj == "all" {
		limit = allProjectsTokenSessionLimit
	}
	built := c.buildMultiWindowTokenSeries(allowed, winSpecs, now, limit)

	out := pyjson.NewObject(
		"generated_at", store.MarkTimeOf(now),
		"scope", scope,
		"project", respProj,
	)
	if multiMode {
		winsObj := pyjson.NewObject()
		for _, w := range winSpecs {
			if ts := built[w.Label]; ts != nil {
				winsObj.Set(w.Label, ts)
			}
		}
		out.Set("windows", winsObj)
	}
	if hasPrimary {
		if ts := built[primaryWin.Label]; ts != nil {
			out.Set("token_series", ts)
		}
	}
	c.ok(out)
	return nil
}

func (c *reqCtx) buildMultiWindowTokenSeries(
	allowed map[string]string,
	winSpecs []pulseWindowSpec,
	now time.Time,
	sessionLimit int,
) map[string]*pyjson.Object {
	out := make(map[string]*pyjson.Object, len(winSpecs))
	var sessList []*pyjson.Object
	if c.app.Sessions != nil && len(allowed) > 0 {
		for _, item := range c.app.Sessions.Brief() {
			proj, _ := item.Value("project").(*pyjson.Object)
			if proj == nil {
				continue
			}
			pid := pyjson.Str(proj.Value("id"))
			if _, ok := allowed[pid]; ok {
				sessList = append(sessList, item)
			}
		}
	}

	parentOf := make(map[string]string, len(sessList))
	sessIDs := make([]string, 0, len(sessList))
	for _, s := range sessList {
		sid := pyjson.Str(s.Value("id"))
		if sid == "" {
			continue
		}
		sessIDs = append(sessIDs, sid)
		if par := strings.TrimSpace(pyjson.Str(s.Value("parent_session_id"))); par != "" && par != sid {
			parentOf[sid] = par
		}
	}
	inSet := make(map[string]bool, len(sessIDs))
	for _, sid := range sessIDs {
		inSet[sid] = true
	}
	resolveRoot := func(sid string) string {
		cur := sid
		visited := map[string]int{sid: 0}
		path := []string{sid}
		for {
			p := parentOf[cur]
			if p == "" || !inSet[p] {
				return cur
			}
			if idx, ok := visited[p]; ok {
				best := path[idx]
				for _, cand := range path[idx+1:] {
					if cand < best {
						best = cand
					}
				}
				return best
			}
			visited[p] = len(path)
			path = append(path, p)
			cur = p
		}
	}

	winReqs := make([]sessions.TokenWindowReq, len(winSpecs))
	for i, w := range winSpecs {
		winReqs[i] = sessions.TokenWindowReq{
			BucketStart: now.Truncate(w.BucketSpan).Add(-time.Duration(w.BucketCnt-1) * w.BucketSpan),
			Span:        w.BucketSpan,
			Count:       w.BucketCnt,
		}
	}

	var multiModelBuckets map[string]map[string][][]sessions.TokenBucket
	if c.app.Sessions != nil && len(sessIDs) > 0 {
		multiModelBuckets = c.app.Sessions.SessionTokenBucketsByModelMultiWindow(sessIDs, winReqs)
	}

	type sessMetaInfo struct {
		obj       *pyjson.Object
		sid       string
		rootID    string
		projID    string
		projName  string
		st        string
		lastT     time.Time
		isRunning bool
		inTok     int64
		outTok    int64
		cacheTok  int64
		totTok    int64
		stalled   bool
	}
	metas := make([]sessMetaInfo, 0, len(sessList))
	for _, s := range sessList {
		sid := pyjson.Str(s.Value("id"))
		if sid == "" {
			continue
		}
		st := strings.ToLower(pyjson.Str(s.Value("status")))
		lastStr := pyjson.Str(s.Value("last_activity_at"))
		if lastStr == "" {
			lastStr = pyjson.Str(s.Value("created_at"))
		}
		lastT := store.ParseTime(lastStr)
		busy, _ := s.Value("busy").(*pyjson.Object)
		var nativeSubN, bgN int64
		if busy != nil {
			if busy.Has("native_subagents") {
				nativeSubN = int64Of(busy.Value("native_subagents"))
			} else {
				nativeSubN = int64Of(busy.Value("subagents"))
			}
			bgN = int64Of(busy.Value("background"))
		}
		isRunning := st == "running" || st == "starting" || st == "stopping" || nativeSubN > 0 || bgN > 0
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
				inTok += subIn
				outTok += subTok - subIn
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
		projID, projName := "", ""
		if pObj, ok := s.Value("project").(*pyjson.Object); ok && pObj != nil {
			projID = pyjson.Str(pObj.Value("id"))
			projName = pyjson.Str(pObj.Value("name"))
		}
		if projName == "" {
			projName = allowed[projID]
		}
		metas = append(metas, sessMetaInfo{
			obj: s, sid: sid, rootID: resolveRoot(sid), projID: projID, projName: projName,
			st: st, lastT: lastT, isRunning: isRunning,
			inTok: inTok, outTok: outTok, cacheTok: cacheTok, totTok: totTok,
			stalled: isRunning && nativeSubN == 0 && bgN == 0 && !lastT.IsZero() && now.Sub(lastT) >= pulseStallAfter,
		})
	}

	for wi, win := range winSpecs {
		req := winReqs[wi]
		bucketCnt := win.BucketCnt
		totBuckets := make([]tokenSeriesBucketAcc, bucketCnt)

		type rootAcc struct {
			root      *sessMetaInfo
			model     string
			projID    string
			projName  string
			running   bool
			stalled   bool
			state     string
			totTok    int64
			children  int64
			tokensWin int64
			buckets   []tokenSeriesBucketAcc
		}
		groups := make(map[string]*rootAcc, len(metas))
		order := make([]string, 0, len(metas))
		roots := make(map[string]*sessMetaInfo, len(metas))
		for i := range metas {
			if metas[i].sid == metas[i].rootID {
				roots[metas[i].rootID] = &metas[i]
			}
		}
		for i := range metas {
			m := &metas[i]
			modelBuckets := multiModelBuckets[m.sid]
			models := make([]string, 0, len(modelBuckets))
			for model, winList := range modelBuckets {
				if wi >= len(winList) {
					continue
				}
				for _, tb := range winList[wi] {
					if tb.Total > 0 || tb.Events > 0 {
						models = append(models, model)
						break
					}
				}
			}
			if len(models) == 0 {
				models = []string{""}
			}
			for _, model := range models {
				key := m.rootID + "\x00" + model
				g := groups[key]
				if g == nil {
					g = &rootAcc{root: roots[m.rootID], model: model, projID: m.projID, projName: m.projName, buckets: make([]tokenSeriesBucketAcc, bucketCnt)}
					groups[key] = g
					order = append(order, key)
				}
				if m.sid == m.rootID {
					g.root = m
					g.projID = m.projID
					g.projName = m.projName
				} else {
					g.children++
				}
				if m.isRunning {
					g.running = true
				}
				hasData := false
				if winList := modelBuckets[model]; wi < len(winList) {
					tb := winList[wi]
					for bi := 0; bi < len(tb) && bi < bucketCnt; bi++ {
						if tb[bi].Total > 0 || tb[bi].Events > 0 {
							hasData = true
							bt := tb[bi].Total
							if bt < tb[bi].Input+tb[bi].Output {
								bt = tb[bi].Input + tb[bi].Output
							}
							g.buckets[bi].in += tb[bi].Input
							g.buckets[bi].out += tb[bi].Output
							g.buckets[bi].cache += tb[bi].CacheRead
							g.buckets[bi].total += bt
							g.buckets[bi].events += tb[bi].Events
							g.totTok += bt
							totBuckets[bi].in += tb[bi].Input
							totBuckets[bi].out += tb[bi].Output
							totBuckets[bi].cache += tb[bi].CacheRead
							totBuckets[bi].total += bt
							totBuckets[bi].events += tb[bi].Events
						}
					}
				}
				if !hasData && len(modelBuckets) == 0 && !m.lastT.IsZero() && !m.lastT.Before(req.BucketStart) {
					idx := int(m.lastT.Sub(req.BucketStart) / req.Span)
					if idx >= 0 && idx < bucketCnt {
						bt := m.totTok
						if bt < m.inTok+m.outTok {
							bt = m.inTok + m.outTok
						}
						g.buckets[idx].in += m.inTok
						g.buckets[idx].out += m.outTok
						g.buckets[idx].cache += m.cacheTok
						g.buckets[idx].total += bt
						g.buckets[idx].events++
						g.totTok += bt
						totBuckets[idx].in += m.inTok
						totBuckets[idx].out += m.outTok
						totBuckets[idx].cache += m.cacheTok
						totBuckets[idx].total += bt
						totBuckets[idx].events++
					}
				}
			}
		}

		cands := make([]*rootAcc, 0, len(order))
		runningCount := 0
		for _, rid := range order {
			g := groups[rid]
			if g == nil || g.root == nil {
				continue
			}
			var sum int64
			for bi := 0; bi < bucketCnt; bi++ {
				bt := g.buckets[bi].total
				if bt < g.buckets[bi].in+g.buckets[bi].out {
					bt = g.buckets[bi].in + g.buckets[bi].out
				}
				sum += bt
			}
			g.tokensWin = sum
			if g.running {
				g.state = "running"
				g.stalled = g.root.stalled
			} else if g.root.st == "error" || g.root.st == "failed" {
				g.state = "error"
			} else if g.root.st == "done" || g.root.st == "completed" || g.root.st == "stopped" || g.root.st == "exited" {
				g.state = "done"
			} else {
				g.state = "idle"
			}
			if g.running || g.tokensWin > 0 {
				cands = append(cands, g)
				if g.running {
					runningCount++
				}
			}
		}
		sort.SliceStable(cands, func(i, j int) bool {
			if cands[i].tokensWin != cands[j].tokensWin {
				return cands[i].tokensWin > cands[j].tokensWin
			}
			if cands[i].running != cands[j].running {
				return cands[i].running
			}
			if cands[i].totTok != cands[j].totTok {
				return cands[i].totTok > cands[j].totTok
			}
			if cands[i].root.sid != cands[j].root.sid {
				return cands[i].root.sid < cands[j].root.sid
			}
			return cands[i].model < cands[j].model
		})

		tokBucketsJSON := make([]any, 0, bucketCnt)
		for bi, b := range totBuckets {
			at := req.BucketStart.Add(time.Duration(bi) * req.Span).Format(time.RFC3339)
			tot := b.total
			if tot < b.in+b.out {
				tot = b.in + b.out
			}
			tokBucketsJSON = append(tokBucketsJSON, pyjson.NewObject(
				"at", at, "input", b.in, "output", b.out, "cache_read", b.cache,
				"total", tot, "events", b.events,
			))
		}
		sessJSON := make([]any, 0, min(sessionLimit, len(cands)))
		for idx := 0; idx < len(cands) && idx < sessionLimit; idx++ {
			g := cands[idx]
			s := g.root.obj
			model := g.model
			seriesID := pyjson.Str(s.Value("id"))
			if model == "" {
				model = "unknown"
			} else {
				seriesID += "::model:" + model
			}
			bVals := make([]any, bucketCnt)
			for bi := 0; bi < bucketCnt; bi++ {
				bt := g.buckets[bi].total
				if bt < g.buckets[bi].in+g.buckets[bi].out {
					bt = g.buckets[bi].in + g.buckets[bi].out
				}
				bVals[bi] = bt
			}
			sessJSON = append(sessJSON, pyjson.NewObject(
				"id", seriesID,
				"session_id", s.Value("id"),
				"title", s.Value("title"),
				"project_id", g.projID,
				"project_name", g.projName,
				"provider", pulseSessionProvider(s),
				"platform", pulseStrVal(s.Value("platform")),
				"model", model,
				"state", g.state,
				"stalled", g.stalled,
				"child_sessions", g.children,
				"total_tokens", g.totTok,
				"tokens_1h", g.tokensWin,
				"color_index", int64(idx%8),
				"buckets", bVals,
			))
		}
		out[win.Label] = pyjson.NewObject(
			"window_label", win.Label,
			"window_minutes", win.WindowMin,
			"window_min", win.WindowMin,
			"bucket_min", win.BucketMin,
			"session_count", int64(len(cands)),
			"running_count", int64(runningCount),
			"buckets", tokBucketsJSON,
			"sessions", sessJSON,
		)
	}
	return out
}

// aggregateBoardTokenSeries merges per-project token_series across ALL visible
// projects on /api/me/board (including historical-only projects with 0 running
// agents and 0 unread cards that are omitted from the board's projects[] feed).
func aggregateBoardTokenSeries(allList []*boardProject, pulses map[string]*pyjson.Object, win pulseWindowSpec, now time.Time) *pyjson.Object {
	bucketCnt := win.BucketCnt
	bucketStart := now.Truncate(win.BucketSpan).Add(-time.Duration(bucketCnt-1) * win.BucketSpan)
	totBuckets := make([]tokenSeriesBucketAcc, bucketCnt)
	atLabels := make([]string, bucketCnt)
	for i := 0; i < bucketCnt; i++ {
		atLabels[i] = bucketStart.Add(time.Duration(i) * win.BucketSpan).Format(time.RFC3339)
	}

	type mergedSess struct {
		obj       *pyjson.Object
		id        string
		tokensWin int64
		totTok    int64
		running   bool
	}
	seenSess := map[string]bool{}
	var allSess []mergedSess
	var totalSessCount, totalRunCount int64

	for _, ip := range allList {
		pulse := pulses[ip.p.id]
		if pulse == nil {
			continue
		}
		ts, ok := pulse.Value("token_series").(*pyjson.Object)
		if !ok || ts == nil {
			continue
		}
		totalSessCount += int64Of(ts.Value("session_count"))
		totalRunCount += int64Of(ts.Value("running_count"))
		if bArr, ok := ts.Value("buckets").([]any); ok {
			off := bucketCnt - len(bArr)
			for i, raw := range bArr {
				dstIdx := off + i
				if dstIdx < 0 || dstIdx >= bucketCnt {
					continue
				}
				bo, ok := raw.(*pyjson.Object)
				if !ok || bo == nil {
					continue
				}
				if at := pyjson.Str(bo.Value("at")); at != "" {
					atLabels[dstIdx] = at
				}
				totBuckets[dstIdx].in += int64Of(bo.Value("input"))
				totBuckets[dstIdx].out += int64Of(bo.Value("output"))
				totBuckets[dstIdx].cache += int64Of(bo.Value("cache_read"))
				totBuckets[dstIdx].total += int64Of(bo.Value("total"))
				totBuckets[dstIdx].events += int64Of(bo.Value("events"))
			}
		}
		if sArr, ok := ts.Value("sessions").([]any); ok {
			for _, raw := range sArr {
				so, ok := raw.(*pyjson.Object)
				if !ok || so == nil {
					continue
				}
				sid := pyjson.Str(so.Value("id"))
				key := sid
				if key == "" {
					key = ip.p.id + ":" + pyjson.Str(so.Value("title"))
				}
				if seenSess[key] {
					continue
				}
				seenSess[key] = true
				cp := pyjson.NewObject()
				for _, k := range so.Keys() {
					cp.Set(k, so.Value(k))
				}
				if pyjson.Str(cp.Value("project_id")) == "" {
					cp.Set("project_id", ip.p.id)
				}
				if pyjson.Str(cp.Value("project_name")) == "" {
					cp.Set("project_name", ip.p.name)
				}
				allSess = append(allSess, mergedSess{
					obj:       cp,
					id:        sid,
					tokensWin: int64Of(cp.Value("tokens_1h")),
					totTok:    int64Of(cp.Value("total_tokens")),
					running:   strings.EqualFold(pyjson.Str(cp.Value("state")), "running"),
				})
			}
		}
	}

	sort.SliceStable(allSess, func(i, j int) bool {
		if allSess[i].tokensWin != allSess[j].tokensWin {
			return allSess[i].tokensWin > allSess[j].tokensWin
		}
		if allSess[i].running != allSess[j].running {
			return allSess[i].running
		}
		if allSess[i].totTok != allSess[j].totTok {
			return allSess[i].totTok > allSess[j].totTok
		}
		return allSess[i].id < allSess[j].id
	})

	tokBucketsJSON := make([]any, 0, bucketCnt)
	for i, b := range totBuckets {
		tot := b.total
		if tot < b.in+b.out {
			tot = b.in + b.out
		}
		tokBucketsJSON = append(tokBucketsJSON, pyjson.NewObject(
			"at", atLabels[i], "input", b.in, "output", b.out, "cache_read", b.cache,
			"total", tot, "events", b.events,
		))
	}
	sessJSON := make([]any, 0, min(allProjectsTokenSessionLimit, len(allSess)))
	for i := 0; i < len(allSess) && i < allProjectsTokenSessionLimit; i++ {
		allSess[i].obj.Set("color_index", int64(i%8))
		sessJSON = append(sessJSON, allSess[i].obj)
	}
	if int64(len(allSess)) > totalSessCount {
		totalSessCount = int64(len(allSess))
	}
	return pyjson.NewObject(
		"window_label", win.Label,
		"window_minutes", win.WindowMin,
		"window_min", win.WindowMin,
		"bucket_min", win.BucketMin,
		"session_count", totalSessCount,
		"running_count", totalRunCount,
		"buckets", tokBucketsJSON,
		"sessions", sessJSON,
	)
}
