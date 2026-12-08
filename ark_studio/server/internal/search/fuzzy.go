// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package search

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/sqlitedb"
	"arkstudio/go/internal/store"
)

func lowerRunes1to1(rs []rune) []rune {
	out := make([]rune, len(rs))
	for i, r := range rs {
		out[i] = unicode.ToLower(r)
	}
	return out
}

func runeIndexAll(hay, needle []rune) [][2]int {
	if len(needle) == 0 || len(needle) > len(hay) {
		return nil
	}
	var out [][2]int
	n := len(needle)
	for i := 0; i <= len(hay)-n; {
		match := true
		for j := 0; j < n; j++ {
			if hay[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			out = append(out, [2]int{i, i + n})
			i += n
			continue
		}
		i++
	}
	return out
}

func isFuzzyWordConnector(r rune) bool {
	return r == '-' || r == '_' || r == '.' || r == ':'
}

func isFuzzyWordRune(r rune) bool {
	if store.IsCJKRune(r) {
		return false
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r) || isFuzzyWordConnector(r)
}

func mergeRanges(in [][2]int) [][2]int {
	if len(in) <= 1 {
		return in
	}
	sort.Slice(in, func(i, j int) bool {
		if in[i][0] != in[j][0] {
			return in[i][0] < in[j][0]
		}
		return in[i][1] < in[j][1]
	})
	out := [][2]int{in[0]}
	for _, r := range in[1:] {
		last := &out[len(out)-1]
		if r[0] <= last[1] {
			if r[1] > last[1] {
				last[1] = r[1]
			}
		} else {
			out = append(out, r)
		}
	}
	return out
}

func findFuzzyTokenRanges(lineLow []rune, tok store.SearchToken) [][2]int {
	if tok.Quoted {
		return nil
	}
	var out [][2]int
	if tok.IsCJK {
		if len(tok.Runes) >= 3 {
			seen := map[string]bool{}
			for i := 0; i < len(tok.Runes)-1; i++ {
				bg := tok.Runes[i : i+2]
				key := string(bg)
				if seen[key] {
					continue
				}
				seen[key] = true
				out = append(out, runeIndexAll(lineLow, bg)...)
			}
		} else if len(tok.Runes) == 2 {
			for i := 0; i < len(lineLow); i++ {
				if lineLow[i] != tok.Runes[0] {
					continue
				}
				limit := min(len(lineLow), i+4)
				for j := i + 1; j < limit; j++ {
					if unicode.IsSpace(lineLow[j]) {
						break
					}
					if lineLow[j] == tok.Runes[1] {
						out = append(out, [2]int{i, j + 1})
						break
					}
				}
			}
		}
		return out
	}
	if len(tok.Runes) < 4 {
		return nil
	}
	// Scan non-CJK word spans for 1-edit-distance or subsequence match.
	n := len(lineLow)
	for i := 0; i < n; {
		if !isFuzzyWordRune(lineLow[i]) {
			i++
			continue
		}
		j := i + 1
		for j < n && isFuzzyWordRune(lineLow[j]) {
			j++
		}
		ws, we := i, j
		for ws < we && isFuzzyWordConnector(lineLow[ws]) {
			ws++
		}
		for we > ws && isFuzzyWordConnector(lineLow[we-1]) {
			we--
		}
		if we > ws {
			word := string(lineLow[ws:we])
			if store.FuzzyWordQuality(tok, word) > 0 {
				out = append(out, [2]int{ws, we})
			}
		}
		i = j
	}
	return out
}

// parseCaseSensitiveTokens extracts tokens preserving original case for Match Case plain-text search.
func parseCaseSensitiveTokens(raw string) [][]rune {
	sq := store.ParseSearchQuery(raw)
	if sq.Empty() {
		return nil
	}
	rawRunes := []rune(sq.Raw)
	rawLow := lowerRunes1to1(rawRunes)
	out := make([][]rune, 0, len(sq.Tokens))
	for _, tok := range sq.Tokens {
		if matches := runeIndexAll(rawLow, tok.Runes); len(matches) > 0 {
			s, e := matches[0][0], matches[0][1]
			out = append(out, append([]rune(nil), rawRunes[s:e]...))
		} else {
			out = append(out, tok.Runes)
		}
	}
	return out
}

func findLineHighlightRanges(lineRunes []rune, sq store.SearchQuery, caseSensitive bool, csTokens [][]rune) ([][2]int, int) {
	if len(lineRunes) == 0 || sq.Empty() {
		return nil, 0
	}
	var ranges [][2]int
	distinct := 0

	if caseSensitive {
		for _, tok := range csTokens {
			if hits := runeIndexAll(lineRunes, tok); len(hits) > 0 {
				distinct++
				ranges = append(ranges, hits...)
			}
		}
	} else {
		lineLow := lowerRunes1to1(lineRunes)
		if len(sq.Tokens) > 1 {
			if phraseHits := runeIndexAll(lineLow, []rune(sq.Lower)); len(phraseHits) > 0 {
				ranges = append(ranges, phraseHits...)
			}
		}
		for _, tok := range sq.Tokens {
			if hits := runeIndexAll(lineLow, tok.Runes); len(hits) > 0 {
				distinct++
				ranges = append(ranges, hits...)
				continue
			}
			if fHits := findFuzzyTokenRanges(lineLow, tok); len(fHits) > 0 {
				distinct++
				ranges = append(ranges, fHits...)
			}
		}
	}
	if len(ranges) == 0 {
		return nil, 0
	}
	merged := mergeRanges(ranges)
	if len(merged) > 20 {
		merged = merged[:20]
	}
	return merged, distinct
}

type scoredLineHit struct {
	item     *pyjson.Object
	distinct int
	lineNo   int
}

func collectFieldLineHits(f nodeField, sq store.SearchQuery, caseSensitive bool, csTokens [][]rune, limit int) []any {
	if f.text == "" || limit <= 0 {
		return nil
	}
	lines := pytext.SplitLines(f.text, false)
	if len(lines) == 0 {
		lines = []string{""}
	}
	var scored []scoredLineHit
	for number, line := range lines {
		rs := []rune(line)
		ranges, distinct := findLineHighlightRanges(rs, sq, caseSensitive, csTokens)
		if len(ranges) == 0 {
			continue
		}
		shown, shifted, offset := clip(rs, ranges)
		h := hit{number + 1, shown, shifted, offset}
		item := pyjson.NewObject("field", f.field)
		item.Update(h.object())
		if f.extra != nil {
			item.Update(f.extra)
		}
		scored = append(scored, scoredLineHit{item: item, distinct: distinct, lineNo: number + 1})
	}
	if len(scored) == 0 {
		return nil
	}
	if len(scored) > 1 {
		sort.SliceStable(scored, func(i, j int) bool {
			if scored[i].distinct != scored[j].distinct {
				return scored[i].distinct > scored[j].distinct
			}
			return scored[i].lineNo < scored[j].lineNo
		})
	}
	if len(scored) > limit {
		scored = scored[:limit]
	}
	out := make([]any, len(scored))
	for i, s := range scored {
		out[i] = s.item
	}
	return out
}

func scoreCaseSensitiveDoc(csTokens [][]rune, rawQuery string, doc store.SearchDoc) store.SearchScore {
	if len(csTokens) == 0 {
		return store.SearchScore{}
	}
	matched := 0
	score := 0.0
	for _, tok := range csTokens {
		ts := string(tok)
		best := 0.0
		if doc.UID == ts {
			best = 125.0
		} else if strings.Contains(doc.UID, ts) {
			best = 55.0
		}
		if strings.Contains(doc.Title, ts) && 40.0 > best {
			best = 40.0
		}
		for _, tg := range doc.Tags {
			if strings.Contains(tg, ts) && 28.0 > best {
				best = 28.0
			}
		}
		if strings.Contains(doc.Body, ts) && 16.0 > best {
			best = 16.0
		}
		for _, c := range doc.Comments {
			if strings.Contains(c, ts) && 10.0 > best {
				best = 10.0
			}
		}
		if best > 0 {
			matched++
			score += best
		}
	}
	if matched == 0 {
		return store.SearchScore{}
	}
	if len(csTokens) > 1 {
		score += float64(matched) * 400.0
		if matched == len(csTokens) {
			score += 300.0
		}
	}
	full := false
	if rawQuery != "" {
		switch {
		case doc.UID == rawQuery:
			score += 2000.0
			full = true
		case strings.Contains(doc.Title, rawQuery):
			score += 220.0
			full = true
		case strings.Contains(doc.Body, rawQuery):
			score += 80.0
			full = true
		}
	}
	return store.SearchScore{Score: score, MatchedTokens: matched, ExactTokens: matched, FullPhrase: full}
}

// iterNodesFuzzy performs multi-term + fuzzy search across uid, title, tags,
// body, and comments of non-archived units, ranking nodes by multi-term
// coverage + field weight (with recency tie-breaker) and highlighting matching
// lines and terms.
func iterNodesFuzzy(ctx context.Context, db *sqlitedb.DB, query string, caseSensitive bool, cancelled func() bool, emit Emit) (*pyjson.Object, error) {
	started := time.Now()
	sq := store.ParseSearchQuery(query)
	if sq.Empty() {
		return nil, &Error{"query is required"}
	}
	var csTokens [][]rune
	if caseSensitive {
		csTokens = parseCaseSensitiveTokens(query)
	}
	rows, err := nodeRows(ctx, db)
	if err != nil {
		return nil, err
	}

	type rankedNode struct {
		row       nodeRow
		score     store.SearchScore
		origIndex int
	}
	var ranked []rankedNode
	truncated, timedOut := false, false

	// Pass 1: score every non-archived row before extracting line highlights so
	// high-relevance older nodes are never dropped behind newer partial hits.
	for idx, row := range rows {
		if cancelled != nil && cancelled() {
			truncated = true
			break
		}
		if time.Since(started) >= TimeLimit {
			timedOut, truncated = true, true
			break
		}

		doc := store.SearchDoc{
			UID:  row.uid,
			Tags: row.visibleTags,
		}
		for _, f := range row.fields {
			switch f.field {
			case "title":
				doc.Title = f.text
			case "body":
				doc.Body = f.text
			case "comment":
				doc.Comments = append(doc.Comments, f.text)
			}
		}

		var sc store.SearchScore
		if caseSensitive {
			sc = scoreCaseSensitiveDoc(csTokens, sq.Raw, doc)
		} else {
			sc = store.ScoreSearchDoc(sq, doc)
		}
		if sc.Score <= 0 {
			continue
		}
		ranked = append(ranked, rankedNode{
			row:       row,
			score:     sc,
			origIndex: idx,
		})
	}

	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score.Score != ranked[j].score.Score {
			return ranked[i].score.Score > ranked[j].score.Score
		}
		return ranked[i].origIndex < ranked[j].origIndex
	})

	// Adaptive per-node line cap prevents a few long documents from exhausting
	// MaxResults (2000) and starving nodes ranked #21..#500.
	perNodeLimit := MaxPerItem
	if n := min(len(ranked), MaxItems); n > 0 {
		if fair := MaxResults / n; fair < perNodeLimit {
			perNodeLimit = max(4, fair)
		}
	}

	// Pass 2: extract highlighted lines only for the top ranked nodes we emit.
	total, found := 0, 0
	for _, r := range ranked {
		if cancelled != nil && cancelled() {
			truncated = true
			break
		}
		if time.Since(started) >= TimeLimit {
			timedOut, truncated = true, true
			break
		}
		if found >= MaxItems || total >= MaxResults {
			truncated = true
			break
		}

		orderedFields := make([]nodeField, 0, len(r.row.fields)+1)
		if r.row.uid != "" {
			orderedFields = append(orderedFields, nodeField{field: "uid", text: r.row.uid})
		}
		var titleFields, tagFields, bodyFields, commentFields []nodeField
		for _, f := range r.row.fields {
			switch f.field {
			case "title":
				titleFields = append(titleFields, f)
			case "tags":
				tagFields = append(tagFields, f)
			case "body":
				bodyFields = append(bodyFields, f)
			default:
				commentFields = append(commentFields, f)
			}
		}
		orderedFields = append(orderedFields, titleFields...)
		orderedFields = append(orderedFields, tagFields...)
		orderedFields = append(orderedFields, bodyFields...)
		orderedFields = append(orderedFields, commentFields...)

		var lines []any
		left := min(perNodeLimit, MaxResults-total)
		for _, f := range orderedFields {
			if left <= 0 {
				break
			}
			hits := collectFieldLineHits(f, sq, caseSensitive, csTokens, left)
			if len(hits) > 0 {
				lines = append(lines, hits...)
				left -= len(hits)
			}
		}
		if len(lines) == 0 {
			continue
		}
		total += len(lines)
		found++
		node := r.row.head.Copy()
		node.Set("matches", lines)
		if !emit(node) {
			return nil, nil
		}
	}
	return pyjson.NewObject("query", query, "total", total, "total_nodes", int64(len(ranked)),
		"truncated", truncated, "timed_out", timedOut, "elapsed_ms", elapsedMS(started)), nil
}
