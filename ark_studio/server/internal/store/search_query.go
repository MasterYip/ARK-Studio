// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"sort"
	"strings"
	"unicode"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/sqlitedb"
)

const (
	maxSearchTokens       = 16
	maxSearchLIKEPatterns = 48
)

// SearchToken is one normalized token or quoted phrase extracted from a query.
type SearchToken struct {
	Raw    string
	Quoted bool
	IsCJK  bool
	Runes  []rune
}

// SearchQuery is a parsed multi-term search query.
type SearchQuery struct {
	Raw    string
	Lower  string
	Tokens []SearchToken
}

// Empty reports whether the query has no searchable terms.
func (q SearchQuery) Empty() bool { return len(q.Tokens) == 0 }

// SearchDoc holds the searchable text fields of a unit.
type SearchDoc struct {
	UID      string
	Title    string
	Tags     []string
	Body     string
	Comments []string
}

// SearchScore is the structured relevance score of a unit against a SearchQuery.
type SearchScore struct {
	Score         float64
	MatchedTokens int
	ExactTokens   int
	FullPhrase    bool
}

// IsCJKRune reports whether r is a CJK ideograph or kana/hangul character.
func IsCJKRune(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}

func isSearchConnector(r rune) bool {
	return r == '-' || r == '_' || r == '.' || r == ':'
}

func isSearchWordRune(r rune) bool {
	if IsCJKRune(r) {
		return false
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r) || isSearchConnector(r)
}

func containsCJK(s string) bool {
	for _, r := range s {
		if IsCJKRune(r) {
			return true
		}
	}
	return false
}

// ParseSearchQuery tokenizes a query on whitespace, punctuation, and CJK/ASCII
// boundaries while preserving quoted phrases, lowercasing, and deduplicating.
func ParseSearchQuery(raw string) SearchQuery {
	stripped := pytext.Strip(raw)
	if stripped == "" {
		return SearchQuery{}
	}
	lower := strings.ToLower(stripped)
	seen := map[string]bool{}
	var tokens []SearchToken

	addToken := func(val string, quoted bool) {
		if len(tokens) >= maxSearchTokens {
			return
		}
		val = strings.ToLower(pytext.Strip(val))
		if !quoted {
			val = strings.TrimFunc(val, isSearchConnector)
		}
		if val == "" || seen[val] {
			return
		}
		seen[val] = true
		rs := []rune(val)
		tokens = append(tokens, SearchToken{
			Raw:    val,
			Quoted: quoted,
			IsCJK:  containsCJK(val),
			Runes:  rs,
		})
	}

	tokenizeSegment := func(seg string) {
		var asciiBuf, cjkBuf strings.Builder
		flushASCII := func() {
			if asciiBuf.Len() > 0 {
				addToken(asciiBuf.String(), false)
				asciiBuf.Reset()
			}
		}
		flushCJK := func() {
			if cjkBuf.Len() > 0 {
				addToken(cjkBuf.String(), false)
				cjkBuf.Reset()
			}
		}
		for _, r := range seg {
			switch {
			case IsCJKRune(r):
				flushASCII()
				cjkBuf.WriteRune(r)
			case isSearchWordRune(r):
				flushCJK()
				asciiBuf.WriteRune(r)
			default:
				flushASCII()
				flushCJK()
			}
		}
		flushASCII()
		flushCJK()
	}

	// Scan for double-quoted phrases ("..." or “...”), tokenizing everything outside.
	runes := []rune(stripped)
	segStart := 0
	for i := 0; i < len(runes); {
		r := runes[i]
		if r == '"' || r == '“' {
			closeQuote := r
			if r == '“' {
				closeQuote = '”'
			}
			end := -1
			for j := i + 1; j < len(runes); j++ {
				if runes[j] == closeQuote {
					end = j
					break
				}
			}
			if end > i {
				if i > segStart {
					tokenizeSegment(string(runes[segStart:i]))
				}
				phrase := pytext.Strip(string(runes[i+1 : end]))
				if phrase != "" {
					addToken(phrase, true)
				}
				i = end + 1
				segStart = i
				continue
			}
		}
		i++
	}
	if segStart < len(runes) {
		tokenizeSegment(string(runes[segStart:]))
	}

	// Fallback for punctuation-only queries (e.g. "---").
	if len(tokens) == 0 {
		addToken(lower, true)
	}
	return SearchQuery{Raw: stripped, Lower: lower, Tokens: tokens}
}

// ExtractSearchWords splits lowercased text into non-CJK word tokens for fuzzy matching.
func ExtractSearchWords(textLower string) []string {
	var words []string
	var buf strings.Builder
	flush := func() {
		if buf.Len() == 0 {
			return
		}
		w := strings.TrimFunc(buf.String(), isSearchConnector)
		buf.Reset()
		if w != "" {
			words = append(words, w)
		}
	}
	for _, r := range textLower {
		if isSearchWordRune(r) {
			buf.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return words
}

// EditDistAtMostOne reports whether two rune slices are within Damerau-Levenshtein distance 1
// (one insertion, deletion, substitution, or adjacent transposition).
func EditDistAtMostOne(a, b []rune) bool {
	la, lb := len(a), len(b)
	if la == lb {
		diff := -1
		for i := 0; i < la; i++ {
			if a[i] != b[i] {
				diff = i
				break
			}
		}
		if diff < 0 {
			return true
		}
		// Single substitution.
		sameSub := true
		for i := diff + 1; i < la; i++ {
			if a[i] != b[i] {
				sameSub = false
				break
			}
		}
		if sameSub {
			return true
		}
		// Single adjacent transposition.
		if diff+1 < la && a[diff] == b[diff+1] && a[diff+1] == b[diff] {
			for i := diff + 2; i < la; i++ {
				if a[i] != b[i] {
					return false
				}
			}
			return true
		}
		return false
	}
	if la+1 == lb {
		a, b = b, a
		la, lb = lb, la
	}
	if la != lb+1 {
		return false
	}
	i := 0
	for i < lb && a[i] == b[i] {
		i++
	}
	for i < lb {
		if a[i+1] != b[i] {
			return false
		}
		i++
	}
	return true
}

// IsWordSubsequence reports whether tok is an ordered subsequence of word
// with reasonable density (used for ASCII fuzzy tokens >= 4 chars).
func IsWordSubsequence(tok, word []rune) (ok bool, prefixAligned bool) {
	if len(tok) < 4 || len(word) <= len(tok) || len(word) > len(tok)*3 {
		return false, false
	}
	ti := 0
	for _, wr := range word {
		if wr == tok[ti] {
			ti++
			if ti == len(tok) {
				break
			}
		}
	}
	if ti < len(tok) {
		return false, false
	}
	prefixAligned = word[0] == tok[0]
	if !prefixAligned && len(tok)*2 < len(word) {
		return false, false
	}
	return true, prefixAligned
}

// CJKBigramOverlap counts how many unique 2-rune bigrams of tokRunes appear in textLower.
func CJKBigramOverlap(tokRunes []rune, textLower string) (matched, total int) {
	if len(tokRunes) < 2 {
		return 0, 0
	}
	seen := map[string]bool{}
	for i := 0; i < len(tokRunes)-1; i++ {
		bg := string(tokRunes[i : i+2])
		if seen[bg] {
			continue
		}
		seen[bg] = true
		total++
		if strings.Contains(textLower, bg) {
			matched++
		}
	}
	return matched, total
}

// HasTightCJKPair reports whether a 2-rune CJK token appears in order in textLower
// separated by at most 2 intervening non-whitespace runes (e.g. "控台" in "控制台").
func HasTightCJKPair(tokRunes []rune, textLower string) bool {
	if len(tokRunes) != 2 {
		return false
	}
	rs := []rune(textLower)
	for i := 0; i < len(rs); i++ {
		if rs[i] != tokRunes[0] {
			continue
		}
		limit := min(len(rs), i+4)
		for j := i + 1; j < limit; j++ {
			if unicode.IsSpace(rs[j]) {
				break
			}
			if rs[j] == tokRunes[1] {
				return true
			}
		}
	}
	return false
}

// FuzzyWordQuality scores an ASCII token (>= 4 runes) against a single lowercased word.
func FuzzyWordQuality(tok SearchToken, word string) float64 {
	if tok.Quoted || tok.IsCJK || len(tok.Runes) < 4 {
		return 0
	}
	wRunes := []rune(word)
	if len(wRunes) < 3 {
		return 0
	}
	if EditDistAtMostOne(tok.Runes, wRunes) {
		return 0.62
	}
	if ok, prefix := IsWordSubsequence(tok.Runes, wRunes); ok {
		if prefix {
			return 0.55
		}
		return 0.48
	}
	return 0
}

// MatchTokenInText returns the match quality in [0, 1.25] and whether the match was exact.
func MatchTokenInText(tok SearchToken, textLower string, words *[]string) (float64, bool) {
	if textLower == "" || tok.Raw == "" {
		return 0, false
	}
	if textLower == tok.Raw {
		return 1.25, true
	}
	if strings.Contains(textLower, tok.Raw) {
		if !tok.IsCJK && !tok.Quoted {
			if *words == nil {
				*words = ExtractSearchWords(textLower)
			}
			for _, w := range *words {
				if w == tok.Raw {
					return 1.10, true
				}
			}
		}
		return 1.0, true
	}
	if tok.Quoted {
		return 0, false
	}
	if tok.IsCJK {
		if len(tok.Runes) >= 3 {
			matched, total := CJKBigramOverlap(tok.Runes, textLower)
			if matched > 0 && total > 0 {
				return 0.35 + 0.35*(float64(matched)/float64(total)), false
			}
		} else if len(tok.Runes) == 2 {
			if HasTightCJKPair(tok.Runes, textLower) {
				return 0.45, false
			}
		}
		return 0, false
	}
	if len(tok.Runes) >= 4 {
		if *words == nil {
			*words = ExtractSearchWords(textLower)
		}
		best := 0.0
		for _, w := range *words {
			if q := FuzzyWordQuality(tok, w); q > best {
				best = q
			}
		}
		if best > 0 {
			return best, false
		}
	}
	return 0, false
}

// ScoreSearchDoc scores one unit document against a parsed SearchQuery.
// Multi-term coverage dominates; field priority is uid exact > title > tags > body > comments;
// full-phrase exact/substring matches receive an additional bonus.
func ScoreSearchDoc(sq SearchQuery, doc SearchDoc) SearchScore {
	if sq.Empty() {
		return SearchScore{}
	}
	const (
		wUIDExact = 100.0
		wUIDSub   = 55.0
		wTitle    = 40.0
		wTags     = 28.0
		wBody     = 16.0
		wComment  = 10.0
	)

	uidL := strings.ToLower(doc.UID)
	titleL := strings.ToLower(doc.Title)
	bodyL := strings.ToLower(doc.Body)

	tagsL := make([]string, 0, len(doc.Tags))
	for _, t := range doc.Tags {
		if !reservedNS[TagNamespace(t)] {
			tagsL = append(tagsL, strings.ToLower(t))
		}
	}
	commentsL := make([]string, 0, len(doc.Comments))
	for _, c := range doc.Comments {
		if c != "" {
			commentsL = append(commentsL, strings.ToLower(c))
		}
	}

	var uidWords, titleWords, bodyWords []string
	tagWords := make([][]string, len(tagsL))
	commentWords := make([][]string, len(commentsL))

	var (
		matchedTokens int
		exactTokens   int
		tokenScoreSum float64
	)

	for _, tok := range sq.Tokens {
		best1, best2 := 0.0, 0.0
		tokExact := false
		record := func(score float64, exact bool) {
			if score <= 0 {
				return
			}
			if exact {
				tokExact = true
			}
			if score > best1 {
				best2 = best1
				best1 = score
			} else if score > best2 {
				best2 = score
			}
		}

		// UID field.
		if uidL != "" {
			if uidL == tok.Raw {
				record(wUIDExact*1.25, true)
			} else if q, ex := MatchTokenInText(tok, uidL, &uidWords); q > 0 {
				record(wUIDSub*q, ex)
			}
		}

		// Title field.
		if titleL != "" {
			if q, ex := MatchTokenInText(tok, titleL, &titleWords); q > 0 {
				record(wTitle*q, ex)
			}
		}

		// Tags field (best across visible tags).
		bestTag, tagExact := 0.0, false
		for i, tl := range tagsL {
			if q, ex := MatchTokenInText(tok, tl, &tagWords[i]); q > bestTag {
				bestTag = q
				tagExact = ex
			}
			if val := TagValue(tl); val != tl {
				var vw []string
				if q, ex := MatchTokenInText(tok, val, &vw); q > bestTag {
					bestTag = q
					tagExact = ex
				}
			}
		}
		if bestTag > 0 {
			record(wTags*bestTag, tagExact)
		}

		// Body field.
		if bodyL != "" {
			if q, ex := MatchTokenInText(tok, bodyL, &bodyWords); q > 0 {
				record(wBody*q, ex)
			}
		}

		// Comments field (best across comments).
		bestComment, commentExact := 0.0, false
		for i, cl := range commentsL {
			if q, ex := MatchTokenInText(tok, cl, &commentWords[i]); q > bestComment {
				bestComment = q
				commentExact = ex
			}
		}
		if bestComment > 0 {
			record(wComment*bestComment, commentExact)
		}

		if best1 > 0 {
			matchedTokens++
			if tokExact {
				exactTokens++
			}
			tokenScoreSum += best1 + 0.15*best2
		}
	}

	if matchedTokens == 0 {
		return SearchScore{}
	}

	score := tokenScoreSum

	// Multi-term coverage dominates so 2/2 hits always rank far above 1/2 partial fallbacks.
	if len(sq.Tokens) > 1 {
		score += float64(matchedTokens) * 400.0
		if matchedTokens == len(sq.Tokens) {
			score += 300.0
			if exactTokens == len(sq.Tokens) {
				score += 150.0
			}
		} else if exactTokens > 0 {
			score += float64(exactTokens) * 40.0
		}
	} else if exactTokens == 1 {
		score += 100.0
	}

	// Full-phrase exact/substring match bonus.
	fullPhrase := false
	if sq.Lower != "" {
		switch {
		case uidL == sq.Lower:
			score += 2000.0
			fullPhrase = true
		case len(sq.Lower) >= 2 && strings.Contains(titleL, sq.Lower):
			score += 220.0
			fullPhrase = true
		case len(sq.Lower) >= 2 && anyContains(tagsL, sq.Lower):
			score += 140.0
			fullPhrase = true
		case len(sq.Lower) >= 2 && strings.Contains(bodyL, sq.Lower):
			score += 80.0
			fullPhrase = true
		case len(sq.Lower) >= 2 && anyContains(commentsL, sq.Lower):
			score += 40.0
			fullPhrase = true
		}
	}

	return SearchScore{
		Score:         score,
		MatchedTokens: matchedTokens,
		ExactTokens:   exactTokens,
		FullPhrase:    fullPhrase,
	}
}

func anyContains(list []string, sub string) bool {
	for _, s := range list {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func escapeLIKE(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

func buildSearchLIKEPatterns(sq SearchQuery) []string {
	seen := map[string]bool{}
	var pats []string
	add := func(pat string) {
		if pat == "" || seen[pat] || len(pats) >= maxSearchLIKEPatterns {
			return
		}
		seen[pat] = true
		pats = append(pats, pat)
	}

	// Pass 1: always include every token's exact LIKE pattern first so fuzzy
	// expansions on early tokens can never crowd out exact matches on later tokens.
	for _, tok := range sq.Tokens {
		add("%" + escapeLIKE(tok.Raw) + "%")
	}

	// Pass 2: fill remaining budget with fuzzy recall expansions (CJK bigrams /
	// tight pairs and ASCII halves / subsequences).
	for _, tok := range sq.Tokens {
		if len(pats) >= maxSearchLIKEPatterns {
			break
		}
		if tok.Quoted {
			continue
		}
		if tok.IsCJK {
			if len(tok.Runes) >= 3 {
				for i := 0; i < len(tok.Runes)-1; i++ {
					add("%" + escapeLIKE(string(tok.Runes[i:i+2])) + "%")
				}
			} else if len(tok.Runes) == 2 {
				r0, r1 := escapeLIKE(string(tok.Runes[0])), escapeLIKE(string(tok.Runes[1]))
				add("%" + r0 + "_" + r1 + "%")
				add("%" + r0 + "__" + r1 + "%")
			}
			continue
		}
		if len(tok.Runes) >= 4 {
			mid := len(tok.Runes) / 2
			add("%" + escapeLIKE(string(tok.Runes[:mid])) + "%")
			add("%" + escapeLIKE(string(tok.Runes[mid:])) + "%")
			if len(tok.Runes) <= 12 {
				var b strings.Builder
				b.WriteByte('%')
				for _, r := range tok.Runes {
					b.WriteString(escapeLIKE(string(r)))
					b.WriteByte('%')
				}
				add(b.String())
			}
		}
	}
	return pats
}

func likeOrClause(col string, n int) string {
	parts := make([]string, n)
	for i := 0; i < n; i++ {
		parts[i] = col + ` LIKE ? ESCAPE '\'`
	}
	return "(" + strings.Join(parts, " OR ") + ")"
}

type scoredUnitCandidate struct {
	id        int64
	score     float64
	updatedAt string
}

// searchScoredUnits fetches candidate units via parameterized SQL OR clauses
// across uid, title, body, visible unit_tags, and unit_comments, then scores
// and ranks them in Go using ScoreSearchDoc.
func (s *Store) searchScoredUnits(ctx context.Context, q sqlitedb.Querier, sq SearchQuery) ([]int64, map[int64]float64, error) {
	pats := buildSearchLIKEPatterns(sq)
	if len(pats) == 0 {
		return nil, nil, nil
	}
	n := len(pats)
	patArgs := make([]any, n)
	for i, p := range pats {
		patArgs[i] = p
	}

	sqlQuery := `SELECT u.id, u.uid, u.title, u.body, u.updated_at FROM units u WHERE u.archived=0 AND (` +
		likeOrClause("u.uid", n) + " OR " +
		likeOrClause("u.title", n) + " OR " +
		likeOrClause("u.body", n) + " OR " +
		`EXISTS (SELECT 1 FROM unit_tags t WHERE t.unit_id=u.id AND t.tag NOT LIKE 'type:%' AND t.tag NOT LIKE 'status:%' AND t.tag NOT LIKE 'importance:%' AND ` + likeOrClause("t.tag", n) + `) OR ` +
		`EXISTS (SELECT 1 FROM unit_comments c WHERE c.unit_id=u.id AND ` + likeOrClause("c.body", n) + `))`

	args := make([]any, 0, n*5)
	for i := 0; i < 5; i++ {
		args = append(args, patArgs...)
	}

	rows, err := sqlitedb.Query(ctx, q, sqlQuery, args...)
	if err != nil {
		return nil, nil, err
	}
	if len(rows) == 0 {
		return []int64{}, map[int64]float64{}, nil
	}

	candIDs := make([]int64, len(rows))
	for i, r := range rows {
		candIDs[i] = r.Int("id")
	}
	idsJSON := string(pyjson.Dumps(candIDs))

	tagsByUnit := map[int64][]string{}
	tagRows, err := sqlitedb.Query(ctx, q,
		`SELECT unit_id, tag FROM unit_tags WHERE unit_id IN (SELECT value FROM json_each(?))`, idsJSON)
	if err != nil {
		return nil, nil, err
	}
	for _, r := range tagRows {
		tag := r.Str("tag")
		if !reservedNS[TagNamespace(tag)] {
			uid := r.Int("unit_id")
			tagsByUnit[uid] = append(tagsByUnit[uid], tag)
		}
	}

	commentsByUnit := map[int64][]string{}
	commentRows, err := sqlitedb.Query(ctx, q,
		`SELECT unit_id, body FROM unit_comments WHERE unit_id IN (SELECT value FROM json_each(?))`, idsJSON)
	if err != nil {
		return nil, nil, err
	}
	for _, r := range commentRows {
		uid := r.Int("unit_id")
		commentsByUnit[uid] = append(commentsByUnit[uid], r.Str("body"))
	}

	var scored []scoredUnitCandidate
	scores := map[int64]float64{}
	for _, r := range rows {
		id := r.Int("id")
		sc := ScoreSearchDoc(sq, SearchDoc{
			UID:      r.Str("uid"),
			Title:    r.Str("title"),
			Tags:     tagsByUnit[id],
			Body:     r.Str("body"),
			Comments: commentsByUnit[id],
		})
		if sc.Score <= 0 {
			continue
		}
		scores[id] = sc.Score
		scored = append(scored, scoredUnitCandidate{
			id:        id,
			score:     sc.Score,
			updatedAt: r.Str("updated_at"),
		})
	}

	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		if scored[i].updatedAt != scored[j].updatedAt {
			return scored[i].updatedAt > scored[j].updatedAt
		}
		return scored[i].id > scored[j].id
	})

	orderedIDs := make([]int64, len(scored))
	for i, c := range scored {
		orderedIDs[i] = c.id
	}
	return orderedIDs, scores, nil
}
