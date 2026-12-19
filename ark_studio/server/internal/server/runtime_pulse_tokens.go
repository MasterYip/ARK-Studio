// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"sort"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sessions"
)

type pulseTokBucket struct {
	in, out, cache, total, events int64
}

type pulseSessRank struct {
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
	buckets              []pulseTokBucket
	modelBuckets         map[string][]pulseTokBucket
}

func pulseModelBucketsFromRaw(byModel map[string][][]sessions.TokenBucket, bucketCnt int) map[string][]pulseTokBucket {
	out := make(map[string][]pulseTokBucket)
	for model, wins := range byModel {
		if len(wins) == 0 || len(wins[0]) == 0 {
			continue
		}
		mb := make([]pulseTokBucket, bucketCnt)
		hasData := false
		for i := 0; i < len(wins[0]) && i < bucketCnt; i++ {
			tb := wins[0][i]
			if tb.Total <= 0 && tb.Events <= 0 {
				continue
			}
			hasData = true
			bt := tb.Total
			if bt < tb.Input+tb.Output {
				bt = tb.Input + tb.Output
			}
			mb[i].in += tb.Input
			mb[i].out += tb.Output
			mb[i].cache += tb.CacheRead
			mb[i].total += bt
			mb[i].events += tb.Events
		}
		if hasData {
			out[model] = mb
		}
	}
	return out
}

// pulseLegacyModelBuckets attributes usage metadata without sampled model
// events to the explicit unknown bucket ("") instead of the session's current
// model.
func pulseLegacyModelBuckets(lastT, bucketStart time.Time, bucketSpan time.Duration, bucketCnt int, totTok, inTok, outTok, cacheTok int64) map[string][]pulseTokBucket {
	out := make(map[string][]pulseTokBucket)
	if lastT.IsZero() || lastT.Before(bucketStart) {
		return out
	}
	idx := int(lastT.Sub(bucketStart) / bucketSpan)
	if idx < 0 || idx >= bucketCnt {
		return out
	}
	bt := totTok
	if bt < inTok+outTok {
		bt = inTok + outTok
	}
	mb := make([]pulseTokBucket, bucketCnt)
	mb[idx].in += inTok
	mb[idx].out += outTok
	mb[idx].cache += cacheTok
	mb[idx].total += bt
	mb[idx].events++
	out[""] = mb
	return out
}

func sumPulseModelBuckets(modelBuckets map[string][]pulseTokBucket, bucketCnt int) []pulseTokBucket {
	sb := make([]pulseTokBucket, bucketCnt)
	for _, mb := range modelBuckets {
		for i := 0; i < bucketCnt; i++ {
			sb[i].in += mb[i].in
			sb[i].out += mb[i].out
			sb[i].cache += mb[i].cache
			sb[i].total += mb[i].total
			sb[i].events += mb[i].events
		}
	}
	return sb
}

func addPulseModelBuckets(dst, src map[string][]pulseTokBucket, bucketCnt int) {
	for model, mb := range src {
		rb := dst[model]
		if rb == nil {
			rb = make([]pulseTokBucket, bucketCnt)
			dst[model] = rb
		}
		for i := 0; i < bucketCnt; i++ {
			rb[i].in += mb[i].in
			rb[i].out += mb[i].out
			rb[i].cache += mb[i].cache
			rb[i].total += mb[i].total
			rb[i].events += mb[i].events
		}
	}
}

// buildPulseTokenSeries builds per-session/per-model curves: models observed on
// usage events keep their own series while legacy samples without model
// metadata stay under "unknown". Rank strictly by selected-window consumption
// (all sessions: running + historical) so live sessions never crowd out
// high-volume completed/stopped sessions (T-0588, T-0787, T-0789).
func buildPulseTokenSeries(projectID string, bucketCnt int, ranked []pulseSessRank, limit int) ([]any, int, int) {
	type curveCandidate struct {
		rankIdx   int
		model     string
		buckets   []pulseTokBucket
		tokensWin int64
		running   bool
	}
	curveCandidates := make([]curveCandidate, 0, len(ranked))
	runningCurveN := 0
	for i := range ranked {
		r := &ranked[i]
		isRun := r.state == "running"
		if len(r.modelBuckets) == 0 {
			if !isRun {
				continue
			}
			curveCandidates = append(curveCandidates, curveCandidate{
				rankIdx: i, model: "", buckets: make([]pulseTokBucket, bucketCnt), running: true,
			})
			runningCurveN++
			continue
		}
		models := make([]string, 0, len(r.modelBuckets))
		for model := range r.modelBuckets {
			models = append(models, model)
		}
		sort.Strings(models)
		for _, model := range models {
			mb := r.modelBuckets[model]
			if mb == nil {
				mb = make([]pulseTokBucket, bucketCnt)
			}
			var tokensWin int64
			for bi := 0; bi < bucketCnt; bi++ {
				bt := mb[bi].total
				if bt < mb[bi].in+mb[bi].out {
					bt = mb[bi].in + mb[bi].out
				}
				tokensWin += bt
			}
			if !isRun && tokensWin == 0 {
				continue
			}
			curveCandidates = append(curveCandidates, curveCandidate{
				rankIdx: i, model: model, buckets: mb, tokensWin: tokensWin, running: isRun,
			})
			if isRun {
				runningCurveN++
			}
		}
	}
	sort.SliceStable(curveCandidates, func(a, b int) bool {
		ca, cb := curveCandidates[a], curveCandidates[b]
		if ca.tokensWin != cb.tokensWin {
			return ca.tokensWin > cb.tokensWin
		}
		if ca.running != cb.running {
			return ca.running
		}
		ra, rb := &ranked[ca.rankIdx], &ranked[cb.rankIdx]
		if ra.tokens != rb.tokens {
			return ra.tokens > rb.tokens
		}
		if ca.rankIdx != cb.rankIdx {
			return ca.rankIdx < cb.rankIdx
		}
		return ca.model < cb.model
	})
	seriesCountByRoot := make(map[int]int, len(ranked))
	for _, cc := range curveCandidates {
		seriesCountByRoot[cc.rankIdx]++
	}
	colorOrdinal := make(map[int]int, len(ranked))
	tokSessions := make([]any, 0, min(limit, len(curveCandidates)))
	for k := 0; k < len(curveCandidates) && k < limit; k++ {
		cc := curveCandidates[k]
		r := &ranked[cc.rankIdx]
		s := r.obj
		sessionID := pyjson.Str(s.Value("id"))
		seriesID := sessionID
		displayModel := cc.model
		if displayModel == "" {
			displayModel = "unknown"
		} else {
			seriesID = sessionID + "::model:" + displayModel
		}
		colorIndex := r.colorIndex
		if seriesCountByRoot[cc.rankIdx] > 1 {
			colorIndex = (r.colorIndex + int64(colorOrdinal[cc.rankIdx])) % 8
		}
		colorOrdinal[cc.rankIdx]++
		bVals := make([]any, bucketCnt)
		for i := 0; i < bucketCnt; i++ {
			bt := cc.buckets[i].total
			if bt < cc.buckets[i].in+cc.buckets[i].out {
				bt = cc.buckets[i].in + cc.buckets[i].out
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
			"id", seriesID,
			"session_id", sessionID,
			"title", s.Value("title"),
			"project_id", pID,
			"project_name", pName,
			"provider", prov,
			"platform", pulseStrVal(s.Value("platform")),
			"model", displayModel,
			"state", r.state,
			"stalled", r.stalled,
			"child_sessions", r.childSessions,
			"total_tokens", cc.tokensWin,
			"tokens_1h", cc.tokensWin,
			"color_index", colorIndex,
			"buckets", bVals,
		))
	}
	return tokSessions, len(curveCandidates), runningCurveN
}
