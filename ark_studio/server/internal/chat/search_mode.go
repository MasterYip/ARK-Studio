// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/pyerr"
	"arkstudio/go/internal/store"
)

const (
	searchModeMaxToolRounds    = 1
	searchModeMaxToolCalls     = 3
	searchModeMaxTokens        = int64(600)
	searchModeMaxUnits         = 14
	searchModeMaxOtherProjects = 8
	searchModeMaxUITargets     = 5
	searchModeMaxDocHits       = 5
	searchModeTopSnippetChars  = 280
	searchModeSnippetChars     = 150
)

var searchModeAllowedTools = map[string]bool{
	"get_unit":          true,
	"search_units":      true,
	"search_ui_targets": true,
	"locate_ui":         true,
	"search_ark_docs":   true,
}

// isSearchModeToolAllowed reports whether a tool name is whitelisted for read-only AI Search.
func isSearchModeToolAllowed(name string) bool {
	return searchModeAllowedTools[name]
}

// SearchModeToolSpecs returns the strict read-only tool subset exposed in AI Search mode.
func SearchModeToolSpecs(scoped bool) []any {
	all := toolSpecs(scoped, true)
	out := make([]any, 0, len(searchModeAllowedTools))
	for _, spec := range all {
		so, ok := spec.(*pyjson.Object)
		if !ok {
			continue
		}
		fn, ok := so.Value("function").(*pyjson.Object)
		if !ok {
			continue
		}
		name, _ := fn.Value("name").(string)
		if isSearchModeToolAllowed(name) {
			out = append(out, spec)
		}
	}
	return out
}

func (e *Env) streamTools() []any {
	if e.SearchMode {
		return SearchModeToolSpecs(e.Scope != nil)
	}
	tools := toolSpecs(e.Scope != nil, true)
	if e.Sessions != nil {
		tools = append(tools, SessionToolSpecs(e.Scope != nil)...)
	}
	if e.API != nil {
		tools = append(tools, APIToolSpecs(e.Scope != nil)...)
	}
	return tools
}

func (e *Env) effectiveStreamConfig(config *pyjson.Object) *pyjson.Object {
	if !e.SearchMode || config == nil {
		return config
	}
	cfg := config.Copy()
	cfg.Set("reasoning_effort", "low")
	cfg.Set("max_output_tokens", searchModeMaxTokens)
	return cfg
}

type retrievedUnit struct {
	projectID   string
	projectName string
	isCurrent   bool
	uid         string
	typ         string
	status      string
	title       string
	excerpt     string
	tags        []string
	updatedAt   string
	score       float64
}

func visibleUnitTags(v any) []string {
	list := toList(v)
	var out []string
	for _, it := range list {
		tag := pytext.Strip(orEmpty(it))
		if tag == "" {
			continue
		}
		ns := store.TagNamespace(tag)
		if ns == "type" || ns == "status" || ns == "importance" {
			continue
		}
		out = append(out, tag)
		if len(out) >= 4 {
			break
		}
	}
	return out
}

// extractMatchingSnippet centers a compact snippet around the highest-coverage
// query token match inside body so deep-body hits are visible to AI Search on round 0.
func extractMatchingSnippet(sq store.SearchQuery, body string, maxChars int) string {
	clean := strings.Join(strings.Fields(body), " ")
	if clean == "" {
		return ""
	}
	rs := []rune(clean)
	if len(rs) <= maxChars {
		return clean
	}
	low := []rune(strings.ToLower(clean))
	bestPos := -1
	bestScore := 0
	for _, tok := range sq.Tokens {
		tr := tok.Runes
		if len(tr) == 0 || len(tr) > len(low) {
			continue
		}
		for i := 0; i <= len(low)-len(tr); i++ {
			ok := true
			for j := range tr {
				if low[i+j] != tr[j] {
					ok = false
					break
				}
			}
			if ok {
				// Count how many distinct tokens appear near this position.
				wStart := max(0, i-maxChars/3)
				wEnd := min(len(low), wStart+maxChars)
				win := string(low[wStart:wEnd])
				score := 0
				for _, t2 := range sq.Tokens {
					if strings.Contains(win, t2.Raw) {
						score++
					}
				}
				if score > bestScore {
					bestScore = score
					bestPos = i
				}
				break
			}
		}
	}
	if bestPos < 0 {
		return pytext.Excerpt(clean, maxChars)
	}
	start := max(0, bestPos-maxChars/3)
	end := min(len(rs), start+maxChars)
	if end-start < maxChars && start > 0 {
		start = max(0, end-maxChars)
	}
	snip := strings.TrimSpace(string(rs[start:end]))
	if start > 0 {
		snip = "…" + snip
	}
	if end < len(rs) {
		snip += "…"
	}
	return snip
}

func (e *Env) retrieveSearchUnits(query string) ([]retrievedUnit, int64) {
	sq := store.ParseSearchQuery(query)
	if sq.Empty() {
		return nil, 0
	}
	seen := map[string]bool{}
	var all []retrievedUnit
	var totalMatched int64

	collectFrom := func(st *store.Store, projID, projName string, isCurrent bool, limit int64) {
		if st == nil || e.Ctx.Err() != nil {
			return
		}
		// Fetch full body (Slim: false) for only the top-K hits so we can rank
		// accurately against full content and extract query-centered snippets.
		data, err := st.ListUnits(e.Ctx, store.Filters{Q: query, Limit: limit, Slim: false}, false)
		if err != nil || data == nil {
			return
		}
		if tot, ok := data.Value("total").(int64); ok && tot > 0 {
			totalMatched += tot
		}
		for _, it := range items(data) {
			o := obj(it)
			uid := orEmpty(o.Value("uid"))
			if uid == "" {
				continue
			}
			key := projID + "/" + uid
			if seen[key] {
				continue
			}
			seen[key] = true
			title := orEmpty(o.Value("title"))
			fullBody := orEmpty(o.Value("body"))
			snipCap := searchModeSnippetChars
			if isCurrent && len(all) < 3 {
				snipCap = searchModeTopSnippetChars
			}
			excerpt := extractMatchingSnippet(sq, fullBody, snipCap)
			if excerpt == "" {
				excerpt = pytext.Excerpt(orEmpty(o.Value("excerpt")), snipCap)
			}
			tags := visibleUnitTags(o.Value("tags"))
			sc := store.ScoreSearchDoc(sq, store.SearchDoc{
				UID:   uid,
				Title: title,
				Tags:  tags,
				Body:  fullBody,
			})
			score := sc.Score
			if score <= 0 {
				// Unit matched in comments beyond uid/title/tags/body.
				score = 10.0
			}
			if isCurrent {
				score += 5.0
			}
			all = append(all, retrievedUnit{
				projectID:   projID,
				projectName: projName,
				isCurrent:   isCurrent,
				uid:         uid,
				typ:         orEmpty(o.Value("type")),
				status:      orEmpty(o.Value("status")),
				title:       title,
				excerpt:     excerpt,
				tags:        tags,
				updatedAt:   orEmpty(o.Value("updated_at")),
				score:       score,
			})
		}
	}

	curID, curName := e.ProjectID, e.ProjectName
	if e.Scope != nil && e.Scope.Current.ID != "" {
		curID = e.Scope.Current.ID
		if e.Scope.Current.Name != "" {
			curName = e.Scope.Current.Name
		}
	}
	collectFrom(e.Store, curID, curName, true, searchModeMaxUnits)

	if e.Scope != nil && e.Scope.Projects != nil && e.Scope.Open != nil {
		if projs, err := e.Scope.Projects(); err == nil {
			scanned := 0
			for _, p := range projs {
				if p.ID == curID || scanned >= searchModeMaxOtherProjects {
					continue
				}
				if e.Ctx.Err() != nil {
					break
				}
				scanned++
				t, err := e.Scope.Open(p.ID, "read")
				if err != nil || t == nil || t.Store == nil {
					continue
				}
				collectFrom(t.Store, p.ID, p.Name, false, 6)
			}
		}
	}

	sort.SliceStable(all, func(i, j int) bool {
		if all[i].score != all[j].score {
			return all[i].score > all[j].score
		}
		if all[i].isCurrent != all[j].isCurrent {
			return all[i].isCurrent
		}
		return all[i].updatedAt > all[j].updatedAt
	})
	if len(all) > searchModeMaxUnits {
		all = all[:searchModeMaxUnits]
	}
	if totalMatched < int64(len(all)) {
		totalMatched = int64(len(all))
	}
	return all, totalMatched
}

// buildSearchRetrievalPack executes the instant 0-round server-side retrieval pass
// across current + accessible project units, UI targets, and ARK docs.
func (e *Env) buildSearchRetrievalPack(query string) string {
	pack, _ := e.buildSearchRetrievalPackWithMeta(query)
	return pack
}

func (e *Env) buildSearchRetrievalPackWithMeta(query string) (string, bool) {
	var sections []string
	hasHits := false

	units, totalMatched := e.retrieveSearchUnits(query)
	if len(units) > 0 {
		hasHits = true
		var lines []string
		header := "#### Matching Units (top " + strconv.Itoa(len(units)) + ")"
		if totalMatched > int64(len(units)) {
			header = "#### Matching Units (showing top " + strconv.Itoa(len(units)) + " of " + strconv.FormatInt(totalMatched, 10) + " matches)"
		}
		lines = append(lines, header)
		for _, u := range units {
			ref := "[" + u.uid + "]"
			projTag := ""
			if !u.isCurrent && u.projectID != "" {
				ref = CrossRef(u.projectID, u.uid)
				if u.projectName != "" {
					projTag = u.projectName + " · "
				}
			}
			meta := projTag + u.typ
			if u.status != "" {
				meta += ", " + u.status
			}
			line := "- " + ref + " (" + meta + ") " + u.title
			if len(u.tags) > 0 {
				line += " [tags: " + strings.Join(u.tags, ", ") + "]"
			}
			if ex := strings.Join(strings.Fields(u.excerpt), " "); ex != "" {
				line += " — " + ex
			}
			lines = append(lines, line)
		}
		sections = append(sections, strings.Join(lines, "\n"))
	} else {
		sections = append(sections, "#### Matching Units\n- (none matched directly)")
	}

	if uiRes, err := e.searchUITargets(pyjson.NewObject("query", query, "limit", int64(searchModeMaxUITargets))); err == nil && uiRes != nil {
		targets := toList(uiRes.Value("targets"))
		if len(targets) > 0 {
			hasHits = true
			var lines []string
			lines = append(lines, "#### Matching UI Locations")
			for _, it := range targets {
				o := obj(it)
				id := orEmpty(o.Value("id"))
				en := orEmpty(o.Value("breadcrumb_en"))
				zh := orEmpty(o.Value("breadcrumb_zh"))
				sum := orEmpty(o.Value("summary"))
				var flags []string
				if pyjson.Truthy(o.Value("full_mode_only")) {
					flags = append(flags, "Full mode only")
				}
				if pyjson.Truthy(o.Value("requires_admin")) {
					flags = append(flags, "Admin only")
				}
				line := "- target_id=`" + id + "` | EN: " + en + " | ZH: " + zh
				if len(flags) > 0 {
					line += " [" + strings.Join(flags, ", ") + "]"
				}
				if sum != "" {
					line += " — " + sum
				}
				lines = append(lines, line)
			}
			sections = append(sections, strings.Join(lines, "\n"))
		}
	}

	if e.Docs != nil {
		if docRes, err := e.searchArkDocs(pyjson.NewObject("query", query, "limit", int64(searchModeMaxDocHits))); err == nil && docRes != nil {
			hits := toList(docRes.Value("hits"))
			if len(hits) > 0 {
				hasHits = true
				var lines []string
				lines = append(lines, "#### Matching ARK Docs")
				for _, it := range hits {
					o := obj(it)
					path := orEmpty(o.Value("path"))
					title := orEmpty(o.Value("title"))
					heading := orEmpty(o.Value("heading"))
					slug := orEmpty(o.Value("slug"))
					snippet := orEmpty(o.Value("snippet"))
					loc := path
					if slug != "" {
						loc += "#" + slug
					}
					label := title
					if heading != "" && heading != title {
						label += " — " + heading
					}
					line := "- `" + loc + "` (" + label + ")"
					if snippet != "" {
						line += ": " + snippet
					}
					lines = append(lines, line)
				}
				sections = append(sections, strings.Join(lines, "\n"))
			}
		}
	}

	return strings.Join(sections, "\n\n"), hasHits
}

func (e *Env) searchSystemPromptWithMeta(query string) (string, bool, error) {
	pack, hasHits := e.buildSearchRetrievalPackWithMeta(query)
	projLine := "Current project: " + e.ProjectName
	if e.ProjectID != "" {
		projLine += " (id " + e.ProjectID + ")"
	}
	toolLine := "Answer directly from the Pre-retrieved Results below in a single pass."
	if !hasHits {
		toolLine = "Pre-retrieval found no direct match; you may run at most 1 quick read-only tool round (<= 3 calls) with alternative keywords, then answer."
	}
	lines := []string{
		"You are ARK Studio's ultra-fast AI Search assistant (strictly read-only).",
		"Start streaming immediately in the user's language: give 3–5 concise, scannable Markdown bullets (~120–300 words max, no fluff or preamble).",
		toolLine,
		"Citations: reference current-project units with [UID] (e.g. [T-0012]), other-project units with [[<project_id>/<UID>]], and UI settings/views with their exact menu path (note Full mode only / Admin only when flagged).",
		"Never invent UIDs, file paths, or UI locations. If nothing relevant exists, say so in one line and suggest refined keywords.",
		"",
		projLine,
		"",
		"### Pre-retrieved Results",
		pack,
	}
	return strings.Join(lines, "\n"), hasHits, nil
}

func (e *Env) searchSystemPrompt(query string) (string, error) {
	prompt, _, err := e.searchSystemPromptWithMeta(query)
	return prompt, err
}

func (e *Env) buildSystemPrompt(query string) (string, error) {
	if e.SearchMode {
		return e.searchSystemPrompt(query)
	}
	return e.systemPrompt()
}

func (e *Env) effectiveSearchQuery(message string) string {
	if q := strings.TrimSpace(e.SearchQuery); q != "" {
		return q
	}
	return strings.TrimSpace(message)
}

func (e *Env) streamSearchLocal(query string, status *pyjson.Object, emit func(*pyjson.Object)) (*pyjson.Object, error) {
	pack := e.buildSearchRetrievalPack(e.effectiveSearchQuery(query))
	answer := "### Search Results\n\n" + pack
	emit(pyjson.NewObject("type", "content", "text", answer))
	return pyjson.NewObject("message", answer, "reasoning", "", "tools", []any{},
		"refresh", false, "suggestions", []any{}, "harness", status.Value("label")), nil
}

// streamSearch runs the fast read-only AI Search streaming loop:
// pre-injected retrieval context; when pre-retrieval already found direct hits,
// omits tools for true 0-round single-pass streaming (~1-4s); when pre-retrieval
// finds no direct hits, exposes the strict 5-tool read-only subset for at most
// 1 fallback round (max 3 calls total). Uses reasoning_effort="low" and max_tokens=600.
func (e *Env) streamSearch(message string, config, status *pyjson.Object, emit func(*pyjson.Object)) (*pyjson.Object, error) {
	rawQuery := e.effectiveSearchQuery(message)
	prompt, hasHits, err := e.searchSystemPromptWithMeta(rawQuery)
	if err != nil {
		return nil, err
	}
	messages := []any{
		pyjson.NewObject("role", "system", "content", prompt),
		pyjson.NewObject("role", "user", "content", message),
	}
	cfg := e.effectiveStreamConfig(config)
	var tools []any
	if !hasHits {
		tools = SearchModeToolSpecs(e.Scope != nil)
	}
	used := []any{}
	uiActions := []any{}
	seenUI := map[string]bool{}
	reasoning, answer := "", ""
	toolRoundsUsed := 0
	toolCallsUsed := 0

	buildResult := func(interrupted bool) *pyjson.Object {
		out := pyjson.NewObject("message", answer, "reasoning", reasoning, "tools", used,
			"refresh", false, "suggestions", []any{}, "harness", status.Value("label"))
		if len(uiActions) > 0 {
			out.Set("ui_actions", uiActions)
		}
		if interrupted {
			out.Set("interrupted", true)
		}
		return out
	}

	for round := 0; round <= searchModeMaxToolRounds; round++ {
		if errors.Is(e.Ctx.Err(), context.Canceled) {
			return buildResult(true), nil
		}
		if err := e.Ctx.Err(); err != nil {
			return buildResult(false), err
		}
		emit(pyjson.NewObject("type", "status", "phase", "thinking"))

		var roundTools []any
		if toolRoundsUsed < searchModeMaxToolRounds && toolCallsUsed < searchModeMaxToolCalls {
			roundTools = tools
		}

		raw, sent, roundReasoning := "", "", ""
		var callKeys []any
		calls := map[string]*pyjson.Object{}
		prefix := ""
		if answer != "" {
			prefix = "\n\n"
		}

		_, err := deepseekStream(e.Ctx, messages, roundTools, cfg, func(delta any) error {
			d, ok := delta.(*pyjson.Object)
			if !ok {
				_, err := get(delta, "reasoning_content")
				return err
			}
			if rc := d.Value("reasoning_content"); pyjson.Truthy(rc) {
				text := pyjson.Str(rc)
				if roundReasoning == "" && reasoning != "" {
					text = "\n\n" + text
				}
				roundReasoning += text
				reasoning += text
				emit(pyjson.NewObject("type", "reasoning", "text", text))
			}
			if c := d.Value("content"); pyjson.Truthy(c) {
				raw += pyjson.Str(c)
				safe := streamSafeContent(raw)
				if pytext.Len(safe) > pytext.Len(sent) {
					text := pytext.SliceFrom(safe, pytext.Len(sent))
					if sent == "" {
						text = prefix + text
					}
					sent = safe
					answer += text
					emit(pyjson.NewObject("type", "content", "text", text))
				}
			}
			tc := d.Value("tool_calls")
			var list []any
			if pyjson.Truthy(tc) {
				var err error
				if list, err = iterate(tc); err != nil {
					return err
				}
			}
			for _, call := range list {
				co, ok := call.(*pyjson.Object)
				if !ok {
					_, err := get(call, "index")
					return err
				}
				var index any = int64(0)
				if v, present := co.Get("index"); present {
					index = v
				}
				key := hashKey(index)
				slot, ok := calls[key]
				if !ok {
					slot = pyjson.NewObject("id", "", "type", "function", "function", pyjson.NewObject("name", "", "arguments", ""))
					calls[key] = slot
					callKeys = append(callKeys, key)
				}
				if id := co.Value("id"); pyjson.Truthy(id) {
					slot.Set("id", id)
				}
				fn := co.Value("function")
				if !pyjson.Truthy(fn) {
					fn = pyjson.NewObject()
				}
				for _, k := range []string{"name", "arguments"} {
					part, err := get(fn, k)
					if err != nil {
						return err
					}
					if !pyjson.Truthy(part) {
						part = ""
					}
					sf := slot.Value("function").(*pyjson.Object)
					cur, curOK := sf.Value(k).(string)
					ps, partOK := part.(string)
					if !curOK || !partOK {
						if curOK {
							return &PyError{"TypeError", "can only concatenate str (not \"" + pyerr.TypeName(part) + "\") to str"}
						}
						return &PyError{"TypeError", "unsupported operand type(s) for +=: '" + pyerr.TypeName(sf.Value(k)) + "' and '" + pyerr.TypeName(part) + "'"}
					}
					sf.Set(k, cur+ps)
				}
			}
			return nil
		})
		if err != nil {
			if errors.Is(e.Ctx.Err(), context.Canceled) {
				return buildResult(true), nil
			}
			return buildResult(false), err
		}

		legacy, clean := parseDSMLToolCalls(raw)
		var toolCalls []any
		for _, k := range callKeys {
			toolCalls = append(toolCalls, calls[k.(string)])
		}
		if len(toolCalls) == 0 {
			toolCalls = legacy
		}
		if pytext.Len(clean) > pytext.Len(sent) && strings.HasPrefix(clean, sent) {
			text := pytext.SliceFrom(clean, pytext.Len(sent))
			if sent == "" {
				text = prefix + text
			}
			answer += text
			emit(pyjson.NewObject("type", "content", "text", text))
		}
		toolCalls, _ = dropCutCalls(toolCalls)
		if len(toolCalls) == 0 || toolRoundsUsed >= searchModeMaxToolRounds {
			if pytext.Strip(answer) == "" {
				answer = "The model returned no answer. Please try again."
				emit(pyjson.NewObject("type", "content", "text", answer))
			}
			return buildResult(false), nil
		}

		assistantMessage := pyjson.NewObject("role", "assistant", "content", clean, "tool_calls", toolCalls)
		if roundReasoning != "" {
			assistantMessage.Set("reasoning_content", strings.TrimLeft(roundReasoning, "\n"))
		}
		messages = append(messages, assistantMessage)

		for index, call := range toolCalls {
			if errors.Is(e.Ctx.Err(), context.Canceled) {
				return buildResult(true), nil
			}
			co := call.(*pyjson.Object)
			fn := co.Value("function")
			if !pyjson.Truthy(fn) {
				fn = pyjson.NewObject()
			}
			fo := obj(fn)
			name := fo.Value("name")
			if !pyjson.Truthy(name) {
				name = ""
			}
			nameStr, _ := name.(string)
			var args any = pyjson.NewObject()
			if a := fo.Value("arguments"); pyjson.Truthy(a) {
				if s, ok := a.(string); ok {
					if v, err := pyjson.Loads(s); err == nil {
						args = v
					}
				}
			}
			if _, ok := args.(*pyjson.Object); !ok {
				args = pyjson.NewObject()
			}
			toolID := co.Value("id")
			if !pyjson.Truthy(toolID) {
				toolID = "search-tool-" + strconv.Itoa(round) + "-" + strconv.Itoa(index)
			}
			co.Set("id", toolID)

			if toolCallsUsed >= searchModeMaxToolCalls {
				skipped := pyjson.NewObject("skipped", true, "reason", "Search mode tool call budget reached (max 3); answer now using retrieved results.")
				used = append(used, pyjson.NewObject("name", name, "args", args, "ok", true, "result", skipped))
				emit(pyjson.NewObject("type", "tool", "id", toolID, "state", "done", "name", name, "args", args, "ok", true, "result", skipped))
				messages = append(messages, toolMessage(toolID, skipped))
				continue
			}
			if !isSearchModeToolAllowed(nameStr) {
				denied := pyjson.NewObject("error", "Tool not allowed in read-only search mode: "+nameStr)
				used = append(used, pyjson.NewObject("name", name, "args", args, "ok", false, "result", denied))
				emit(pyjson.NewObject("type", "tool", "id", toolID, "state", "done", "name", name, "args", args, "ok", false, "result", denied))
				messages = append(messages, toolMessage(toolID, denied))
				continue
			}

			toolCallsUsed++
			emit(pyjson.NewObject("type", "tool", "id", toolID, "name", name, "args", args, "state", "running"))
			result, _, err := e.executeTool(name, args)
			if err != nil {
				if errors.Is(e.Ctx.Err(), context.Canceled) {
					return buildResult(true), nil
				}
				return buildResult(false), err
			}
			used = append(used, pyjson.NewObject("name", name, "args", args, "ok", !result.Has("error"), "result", result))
			emit(pyjson.NewObject("type", "tool", "id", toolID, "state", "done", "name", name, "args", args,
				"ok", !result.Has("error"), "result", result))
			if action := collectUIAction(name, result, seenUI, &uiActions); action != nil {
				emit(pyjson.NewObject("type", "ui_action", "action", action))
			}
			messages = append(messages, toolMessage(toolID, result))
		}
		toolRoundsUsed++
	}

	if pytext.Strip(answer) == "" {
		answer = "The model returned no answer. Please try again."
		emit(pyjson.NewObject("type", "content", "text", answer))
	}
	return buildResult(false), nil
}
