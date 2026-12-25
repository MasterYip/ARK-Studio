// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/secretredact"
)

// assistantPaginationReq carries stateless pagination parameters for an
// in-process Assistant API call (T-0956). Continuation always re-executes the
// underlying read-only request with live RBAC and full-response redaction.
type assistantPaginationReq struct {
	Offset              int
	ExpectedFingerprint string
	Continuable         bool
	MaxBytes            int
}

func assistantContentFingerprint(redacted string) string {
	sum := sha256.Sum256([]byte(redacted))
	return hex.EncodeToString(sum[:8])
}

func isVolatileFingerprintKey(k string) bool {
	switch k {
	case "checked_at", "now", "generated_at", "fetched_at", "server_time":
		return true
	default:
		return false
	}
}

func stripVolatileFingerprintKeys(v any, depth int) any {
	if v == nil || depth > 8 {
		return v
	}
	switch x := v.(type) {
	case *pyjson.Object:
		cp := pyjson.NewObject()
		for _, k := range x.Keys() {
			if isVolatileFingerprintKey(k) {
				continue
			}
			cp.Set(k, stripVolatileFingerprintKeys(x.Value(k), depth+1))
		}
		return cp
	case []any:
		cp := make([]any, len(x))
		for i, elem := range x {
			cp[i] = stripVolatileFingerprintKeys(elem, depth+1)
		}
		return cp
	default:
		return v
	}
}

func assistantJSONFingerprint(parsed any) string {
	stable := stripVolatileFingerprintKeys(parsed, 0)
	sum := sha256.Sum256(pyjson.Dumps(stable))
	return hex.EncodeToString(sum[:8])
}

type jsonPathStep struct {
	key     string
	index   int
	isIndex bool
}

func formatJSONPath(steps []jsonPathStep) string {
	if len(steps) == 0 {
		return "$"
	}
	var b strings.Builder
	b.WriteByte('$')
	for _, s := range steps {
		if s.isIndex {
			fmt.Fprintf(&b, "[%d]", s.index)
		} else {
			b.WriteByte('.')
			b.WriteString(s.key)
		}
	}
	return b.String()
}

func jsonPathHasPrefix(path, prefix []jsonPathStep) bool {
	if len(path) < len(prefix) {
		return false
	}
	for i := range prefix {
		if path[i] != prefix[i] {
			return false
		}
	}
	return true
}

func clonePath(p []jsonPathStep, next jsonPathStep) []jsonPathStep {
	cp := make([]jsonPathStep, len(p)+1)
	copy(cp, p)
	cp[len(p)] = next
	return cp
}

type arrayCandidate struct {
	found bool
	path  []jsonPathStep
	items []any
	bytes int
}

type stringCandidate struct {
	found bool
	path  []jsonPathStep
	str   string
	bytes int
}

func findPaginationCandidates(v any, path []jsonPathStep, depth int, bestArr *arrayCandidate, bestStr *stringCandidate) {
	if depth > 4 || v == nil {
		return
	}
	switch x := v.(type) {
	case []any:
		n := len(pyjson.Dumps(x))
		if !bestArr.found || n > bestArr.bytes {
			cp := make([]jsonPathStep, len(path))
			copy(cp, path)
			*bestArr = arrayCandidate{found: true, path: cp, items: x, bytes: n}
		}
		if len(x) <= 4 {
			for i, elem := range x {
				findPaginationCandidates(elem, clonePath(path, jsonPathStep{index: i, isIndex: true}), depth+1, bestArr, bestStr)
			}
		}
	case *pyjson.Object:
		for _, k := range x.Keys() {
			findPaginationCandidates(x.Value(k), clonePath(path, jsonPathStep{key: k}), depth+1, bestArr, bestStr)
		}
	case string:
		n := len(x)
		if !bestStr.found || n > bestStr.bytes {
			cp := make([]jsonPathStep, len(path))
			copy(cp, path)
			*bestStr = stringCandidate{found: true, path: cp, str: x, bytes: n}
		}
	}
}

func cloneJSONReplacingPath(v any, path []jsonPathStep, replacement any) any {
	if len(path) == 0 {
		return replacement
	}
	step := path[0]
	switch x := v.(type) {
	case *pyjson.Object:
		if step.isIndex {
			return v
		}
		cp := pyjson.NewObject()
		for _, k := range x.Keys() {
			if k == step.key {
				cp.Set(k, cloneJSONReplacingPath(x.Value(k), path[1:], replacement))
			} else {
				cp.Set(k, x.Value(k))
			}
		}
		return cp
	case []any:
		if !step.isIndex || step.index < 0 || step.index >= len(x) {
			return v
		}
		cp := make([]any, len(x))
		copy(cp, x)
		cp[step.index] = cloneJSONReplacingPath(x[step.index], path[1:], replacement)
		return cp
	default:
		return v
	}
}

// trimNonTargetSiblings compacts oversized non-target fields in a JSON shell
// only when the shell itself would consume more than half the response budget.
func trimNonTargetSiblings(v any, targetPath []jsonPathStep, maxLeafBytes int, depth int) any {
	if v == nil || depth > 5 {
		return v
	}
	if len(targetPath) == 0 {
		return v
	}
	step := targetPath[0]
	switch x := v.(type) {
	case *pyjson.Object:
		cp := pyjson.NewObject()
		for _, k := range x.Keys() {
			val := x.Value(k)
			if !step.isIndex && k == step.key {
				cp.Set(k, trimNonTargetSiblings(val, targetPath[1:], maxLeafBytes, depth+1))
			} else {
				cp.Set(k, shrinkValue(val, maxLeafBytes, depth+1))
			}
		}
		return cp
	case []any:
		cp := make([]any, len(x))
		for i, elem := range x {
			if step.isIndex && i == step.index {
				cp[i] = trimNonTargetSiblings(elem, targetPath[1:], maxLeafBytes, depth+1)
			} else {
				cp[i] = shrinkValue(elem, maxLeafBytes, depth+1)
			}
		}
		return cp
	default:
		return v
	}
}

func shrinkValue(v any, maxStrBytes int, depth int) any {
	if v == nil {
		return nil
	}
	if maxStrBytes < 64 {
		maxStrBytes = 64
	}
	switch x := v.(type) {
	case string:
		if len(x) <= maxStrBytes {
			return x
		}
		return truncateUTF8Bytes(x, maxStrBytes) + "…"
	case *pyjson.Object:
		if depth > 4 {
			return "[truncated]"
		}
		cp := pyjson.NewObject()
		for _, k := range x.Keys() {
			cp.Set(k, shrinkValue(x.Value(k), maxStrBytes, depth+1))
		}
		return cp
	case []any:
		if depth > 4 {
			return []any{}
		}
		limit := len(x)
		if limit > 8 {
			limit = 8
		}
		cp := make([]any, limit)
		for i := 0; i < limit; i++ {
			cp[i] = shrinkValue(x[i], maxStrBytes/2, depth+1)
		}
		return cp
	default:
		return v
	}
}

func shrinkSingleItemToFit(item any, budget int) any {
	if budget < 256 {
		budget = 256
	}
	if len(pyjson.Dumps(item)) <= budget {
		return item
	}
	for maxLeaf := budget / 2; maxLeaf >= 64; maxLeaf /= 2 {
		shrunk := shrinkValue(item, maxLeaf, 0)
		if len(pyjson.Dumps(shrunk)) <= budget {
			return shrunk
		}
	}
	// Ultimate fallback: keep identifying keys if object, else truncated string.
	if obj, ok := item.(*pyjson.Object); ok {
		slim := pyjson.NewObject()
		for _, k := range []string{"id", "uid", "title", "name", "status", "type", "path"} {
			if val, has := obj.Get(k); has {
				slim.Set(k, shrinkValue(val, 200, 0))
			}
		}
		slim.Set("_item_truncated", true)
		if len(pyjson.Dumps(slim)) <= budget {
			return slim
		}
	}
	raw := string(pyjson.Dumps(item))
	return pyjson.NewObject("_item_truncated", true, "preview", truncateUTF8Bytes(raw, budget/2)+"…")
}

func formatAssistantAPIResponseWithPagination(
	rec *assistantResponseRecorder,
	extraSecrets []string,
	req assistantPaginationReq,
) (int, *pyjson.Object, string, string) {
	code := rec.code
	ok := code >= 200 && code < 300
	ct := rec.header.Get("Content-Type")
	rawBytes := rec.body.Bytes()

	if !isTextLikeContentType(ct) {
		out := pyjson.NewObject(
			"ok", ok,
			"status", int64(code),
			"binary", true,
			"content_type", ct,
			"bytes", int64(len(rawBytes)),
		)
		if !ok {
			out.Set("error", fmt.Sprintf("HTTP %d binary response", code))
			return code, out, fmt.Sprintf("HTTP %d binary response", code), ""
		}
		return code, out, "", ""
	}

	// Always redact the full captured body BEFORE any slicing or pagination so
	// secrets spanning a page boundary are still redacted.
	redacted, redactedN := secretredact.Text(string(rawBytes), extraSecrets)

	if !ok {
		errMsg := fmt.Sprintf("HTTP %d", code)
		errCode := ""
		if parsed, err := pyjson.Loads(redacted); err == nil {
			if obj, isObj := parsed.(*pyjson.Object); isObj {
				if eObj, isEObj := obj.Value("error").(*pyjson.Object); isEObj && eObj != nil {
					if m := strings.TrimSpace(pyjson.Str(eObj.Value("message"))); m != "" {
						errMsg = m
					}
					errCode = strings.TrimSpace(pyjson.Str(eObj.Value("code")))
				} else if m := strings.TrimSpace(pyjson.Str(obj.Value("message"))); m != "" {
					errMsg = m
				}
			}
		} else if trimmed := strings.TrimSpace(redacted); trimmed != "" {
			errMsg = truncateRunes(trimmed, 400)
		}
		out := pyjson.NewObject("ok", false, "status", int64(code), "error", errMsg)
		if errCode != "" {
			out.Set("code", errCode)
		}
		if redactedN > 0 {
			out.Set("redacted_secrets", int64(redactedN))
		}
		return code, out, errMsg, errCode
	}

	maxBytes := req.MaxBytes
	if maxBytes <= 0 {
		maxBytes = maxAssistantAPIResponseBytes
	}
	fp := assistantContentFingerprint(redacted)
	dataChanged := req.ExpectedFingerprint != "" && req.ExpectedFingerprint != fp

	// Fast path: full response fits within budget and caller did not ask for a later page.
	if !rec.overflow && req.Offset <= 0 {
		if parsed, err := pyjson.Loads(redacted); err == nil {
			out := pyjson.NewObject("ok", true, "status", int64(code), "data", parsed)
			if redactedN > 0 {
				out.Set("redacted_secrets", int64(redactedN))
			}
			if len(pyjson.Dumps(out)) <= maxBytes {
				return code, out, "", ""
			}
			jfp := assistantJSONFingerprint(parsed)
			jChanged := req.ExpectedFingerprint != "" && req.ExpectedFingerprint != jfp
			return paginateAssistantJSON(code, parsed, redacted, redactedN, jfp, jChanged, req, maxBytes)
		}
		out := pyjson.NewObject("ok", true, "status", int64(code), "text", redacted)
		if redactedN > 0 {
			out.Set("redacted_secrets", int64(redactedN))
		}
		if len(pyjson.Dumps(out)) <= maxBytes {
			return code, out, "", ""
		}
		return paginateAssistantPlainText(code, redacted, redactedN, fp, dataChanged, req, maxBytes, false)
	}

	// Capture overflow (>2 MB): JSON is likely truncated in memory; return valid
	// JSON wrapping UTF-8 rune chunks and explicitly mark total size unknown.
	if rec.overflow {
		return paginateAssistantPlainText(code, redacted, redactedN, fp, dataChanged, req, maxBytes, true)
	}

	// Continuation page (req.Offset > 0) or oversized non-overflow response.
	if parsed, err := pyjson.Loads(redacted); err == nil {
		jfp := assistantJSONFingerprint(parsed)
		jChanged := req.ExpectedFingerprint != "" && req.ExpectedFingerprint != jfp
		return paginateAssistantJSON(code, parsed, redacted, redactedN, jfp, jChanged, req, maxBytes)
	}
	return paginateAssistantPlainText(code, redacted, redactedN, fp, dataChanged, req, maxBytes, false)
}

func paginateAssistantJSON(
	code int,
	parsed any,
	redacted string,
	redactedN int,
	fp string,
	dataChanged bool,
	req assistantPaginationReq,
	maxBytes int,
) (int, *pyjson.Object, string, string) {
	var bestArr arrayCandidate
	var bestStr stringCandidate
	findPaginationCandidates(parsed, nil, 0, &bestArr, &bestStr)

	chooseArray := bestArr.found && len(bestArr.items) > 0 &&
		(len(bestArr.items) > 1 || !bestStr.found || !jsonPathHasPrefix(bestStr.path, bestArr.path)) &&
		(bestArr.bytes >= bestStr.bytes || (len(bestArr.items) > 1 && bestArr.bytes >= maxBytes/3))

	if chooseArray {
		return paginateAssistantJSONArray(code, parsed, bestArr, redacted, redactedN, fp, dataChanged, req, maxBytes)
	}
	if bestStr.found && utf8.RuneCountInString(bestStr.str) > 0 {
		return paginateAssistantJSONTextField(code, parsed, bestStr, redacted, redactedN, fp, dataChanged, req, maxBytes)
	}
	return paginateAssistantPlainText(code, redacted, redactedN, fp, dataChanged, req, maxBytes, false)
}

func applyCommonPaginationFields(
	out, pag *pyjson.Object,
	redactedN int,
	fp string,
	dataChanged bool,
	hasMore bool,
	nextOffset int,
	continuable bool,
	overflow bool,
) {
	out.Set("content_fingerprint", fp)
	out.Set("continuable", continuable)
	pag.Set("content_fingerprint", fp)
	pag.Set("continuable", continuable)
	out.Set("has_more", hasMore)
	pag.Set("has_more", hasMore)
	if hasMore && continuable {
		out.Set("next_offset", int64(nextOffset))
		pag.Set("next_offset", int64(nextOffset))
	}
	if redactedN > 0 {
		out.Set("redacted_secrets", int64(redactedN))
	}
	if dataChanged {
		warn := "Response content changed since the previous page (content_fingerprint mismatch); re-read from page_offset=0 if exact completeness is required."
		out.Set("data_changed", true)
		out.Set("data_changed_warning", warn)
		pag.Set("data_changed", true)
	}
	if overflow {
		if hasMore && continuable {
			out.Set("hint", fmt.Sprintf("Response exceeded the 2 MB capture cap (total size unknown). Pass page_offset=%d and content_fingerprint=%q to read more of the captured prefix, or narrow the query with server filters (e.g. slim=1, unit=, limit=).", nextOffset, fp))
		} else {
			out.Set("hint", "Response exceeded the 2 MB capture cap (total size unknown). Narrow the query with server filters (e.g. slim=1, unit=, limit=).")
		}
	} else if !continuable {
		out.Set("hint", "Write response exceeded the size limit; showing partial result only. Write requests are never re-executed for pagination—use a read endpoint to inspect full details.")
	} else if hasMore {
		out.Set("hint", fmt.Sprintf("Response truncated to stay within the %d KB limit. Call again with page_offset=%d and content_fingerprint=%q to read the next page; do not claim missing items until has_more is false.", maxAssistantAPIResponseBytes/1024, nextOffset, fp))
	}
}

func finalizeReturnedBytes(out *pyjson.Object) int {
	n := len(pyjson.Dumps(out))
	out.Set("returned_bytes", int64(n))
	n2 := len(pyjson.Dumps(out))
	if n2 != n {
		out.Set("returned_bytes", int64(n2))
		n2 = len(pyjson.Dumps(out))
	}
	return n2
}

func paginateAssistantJSONArray(
	code int,
	parsed any,
	cand arrayCandidate,
	redacted string,
	redactedN int,
	fp string,
	dataChanged bool,
	req assistantPaginationReq,
	maxBytes int,
) (int, *pyjson.Object, string, string) {
	items := cand.items
	totalItems := len(items)
	start := req.Offset
	if start < 0 {
		start = 0
	}
	if start > totalItems {
		start = totalItems
	}

	shell := cloneJSONReplacingPath(parsed, cand.path, []any{})
	if len(pyjson.Dumps(shell)) > maxBytes/2 {
		shell = trimNonTargetSiblings(shell, cand.path, 512, 0)
	}
	pathLabel := formatJSONPath(cand.path)

	build := func(chosen []any, hasMore bool, nextOffset int, itemTrunc bool) (*pyjson.Object, int) {
		dataObj := cloneJSONReplacingPath(shell, cand.path, chosen)
		pag := pyjson.NewObject(
			"mode", "array",
			"path", pathLabel,
			"offset", int64(start),
			"returned_items", int64(len(chosen)),
			"total_items", int64(totalItems),
		)
		if itemTrunc {
			pag.Set("item_truncated", true)
		}
		out := pyjson.NewObject(
			"ok", true,
			"status", int64(code),
			"truncated", true,
			"total_bytes", int64(len(redacted)),
			"returned_bytes", int64(0),
			"offset", int64(start),
			"returned_items", int64(len(chosen)),
			"total_items", int64(totalItems),
		)
		applyCommonPaginationFields(out, pag, redactedN, fp, dataChanged, hasMore, nextOffset, req.Continuable, false)
		out.Set("pagination", pag)
		out.Set("data", dataObj)
		n := finalizeReturnedBytes(out)
		return out, n
	}

	_, emptyBytes := build([]any{}, true, totalItems, true)
	chosen := []any{}
	itemTrunc := false
	est := emptyBytes + 32

	for i := start; i < totalItems; i++ {
		itemSize := len(pyjson.Dumps(items[i])) + 2
		if len(chosen) > 0 && est+itemSize > maxBytes {
			break
		}
		if len(chosen) == 0 && emptyBytes+itemSize+32 > maxBytes {
			budget := maxBytes - emptyBytes - 64
			chosen = append(chosen, shrinkSingleItemToFit(items[i], budget))
			itemTrunc = true
			break
		}
		chosen = append(chosen, items[i])
		est += itemSize
	}

	nextOffset := start + len(chosen)
	hasMore := nextOffset < totalItems
	out, actualBytes := build(chosen, hasMore, nextOffset, itemTrunc)
	for actualBytes > maxBytes && len(chosen) > 1 {
		chosen = chosen[:len(chosen)-1]
		nextOffset = start + len(chosen)
		hasMore = nextOffset < totalItems
		out, actualBytes = build(chosen, hasMore, nextOffset, itemTrunc)
	}
	if actualBytes > maxBytes && len(chosen) == 1 {
		budget := maxBytes - emptyBytes - 64
		chosen[0] = shrinkSingleItemToFit(items[start], budget)
		itemTrunc = true
		out, _ = build(chosen, hasMore, nextOffset, itemTrunc)
	}
	return code, out, "", ""
}

func paginateAssistantJSONTextField(
	code int,
	parsed any,
	cand stringCandidate,
	redacted string,
	redactedN int,
	fp string,
	dataChanged bool,
	req assistantPaginationReq,
	maxBytes int,
) (int, *pyjson.Object, string, string) {
	runes := []rune(cand.str)
	totalChars := len(runes)
	start := req.Offset
	if start < 0 {
		start = 0
	}
	if start > totalChars {
		start = totalChars
	}

	shell := cloneJSONReplacingPath(parsed, cand.path, "")
	if len(pyjson.Dumps(shell)) > maxBytes/2 {
		shell = trimNonTargetSiblings(shell, cand.path, 512, 0)
	}
	pathLabel := formatJSONPath(cand.path)

	build := func(end int) (*pyjson.Object, int) {
		chunk := string(runes[start:end])
		returnedChars := end - start
		hasMore := end < totalChars
		dataObj := cloneJSONReplacingPath(shell, cand.path, chunk)
		pag := pyjson.NewObject(
			"mode", "text_field",
			"path", pathLabel,
			"offset", int64(start),
			"returned_chars", int64(returnedChars),
			"total_chars", int64(totalChars),
		)
		out := pyjson.NewObject(
			"ok", true,
			"status", int64(code),
			"truncated", true,
			"total_bytes", int64(len(redacted)),
			"returned_bytes", int64(0),
			"offset", int64(start),
			"returned_chars", int64(returnedChars),
			"total_chars", int64(totalChars),
		)
		applyCommonPaginationFields(out, pag, redactedN, fp, dataChanged, hasMore, end, req.Continuable, false)
		out.Set("pagination", pag)
		out.Set("data", dataObj)
		n := finalizeReturnedBytes(out)
		return out, n
	}

	bestEnd := start
	if start < totalChars {
		hi := start + maxBytes
		if hi > totalChars {
			hi = totalChars
		}
		lo := start + 1
		for lo <= hi {
			mid := lo + (hi-lo)/2
			_, sz := build(mid)
			if sz <= maxBytes {
				bestEnd = mid
				lo = mid + 1
			} else {
				hi = mid - 1
			}
		}
		if bestEnd == start {
			bestEnd = start + 1
		}
	}
	out, _ := build(bestEnd)
	return code, out, "", ""
}

func paginateAssistantPlainText(
	code int,
	redacted string,
	redactedN int,
	fp string,
	dataChanged bool,
	req assistantPaginationReq,
	maxBytes int,
	overflow bool,
) (int, *pyjson.Object, string, string) {
	runes := []rune(redacted)
	totalChars := len(runes)
	start := req.Offset
	if start < 0 {
		start = 0
	}
	if start > totalChars {
		start = totalChars
	}

	build := func(end int) (*pyjson.Object, int) {
		chunk := string(runes[start:end])
		returnedChars := end - start
		hasMore := end < totalChars
		pag := pyjson.NewObject(
			"mode", "text",
			"offset", int64(start),
			"returned_chars", int64(returnedChars),
		)
		out := pyjson.NewObject(
			"ok", true,
			"status", int64(code),
			"truncated", true,
			"returned_bytes", int64(0),
			"offset", int64(start),
			"returned_chars", int64(returnedChars),
		)
		if overflow {
			out.Set("total_bytes_unknown", true)
			out.Set("captured_bytes", int64(len(redacted)))
			out.Set("captured_chars", int64(totalChars))
			pag.Set("total_unknown", true)
			pag.Set("captured_bytes", int64(len(redacted)))
			pag.Set("captured_chars", int64(totalChars))
		} else {
			out.Set("total_bytes", int64(len(redacted)))
			out.Set("total_chars", int64(totalChars))
			pag.Set("total_chars", int64(totalChars))
		}
		applyCommonPaginationFields(out, pag, redactedN, fp, dataChanged, hasMore, end, req.Continuable, overflow)
		out.Set("pagination", pag)
		out.Set("text", chunk)
		n := finalizeReturnedBytes(out)
		return out, n
	}

	bestEnd := start
	if start < totalChars {
		hi := start + maxBytes
		if hi > totalChars {
			hi = totalChars
		}
		lo := start + 1
		for lo <= hi {
			mid := lo + (hi-lo)/2
			_, sz := build(mid)
			if sz <= maxBytes {
				bestEnd = mid
				lo = mid + 1
			} else {
				hi = mid - 1
			}
		}
		if bestEnd == start {
			bestEnd = start + 1
		}
	}
	out, _ := build(bestEnd)
	return code, out, "", ""
}
