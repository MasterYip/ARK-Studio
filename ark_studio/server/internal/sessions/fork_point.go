// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
)

// end records complete raw stream byte offsets observed by the transcript
// builder. A provider packet can contain several items. When the selected
// item ends inside one packet, keep the parsed prefix of that packet only.
type forkPoint struct {
	end      [2]int64
	fragment string
	images   []any
	key      string
}

func (b *transcriptBuilder) enableForkPoints(in TranscriptInput) {
	b.forkPoints = map[string]forkPoint{}
	b.forkSession = in.SessionID
	if len(b.items) > 0 {
		b.markForkPoint(b.items[0])
	}
}

func (b *transcriptBuilder) markForkPoint(item *pyjson.Object) {
	if b.forkPoints == nil || (item.Value("type") != "message" && item.Value("type") != "error") {
		return
	}
	point := forkPoint{end: b.forkCursor}
	if len(b.forkPrefix) > 0 {
		point.end = b.forkPrev
		for _, event := range b.forkPrefix {
			point.fragment += string(pyjson.Dumps(event)) + "\n"
		}
	}
	if item.Value("type") == "error" && item.Value("source") == "meta" {
		point.fragment = string(pyjson.Dumps(item)) + "\n"
	}
	b.forkPoints[strOr(item.Value("id"))] = point
}

func (p forkPoint) token(session string, item *pyjson.Object) string {
	hash := sha256.New()
	fmt.Fprintf(hash, "%s\x00%s\x00%d,%d\x00%s\x00%s", session, item.Value("id"), p.end[0], p.end[1], item.Value("role"), item.Value("text"))
	return fmt.Sprintf("%s.%x", item.Value("id"), hash.Sum(nil)[:12])
}

func (b *transcriptBuilder) withForkPoints(data *pyjson.Object) *pyjson.Object {
	items := make([]any, 0)
	for _, it := range objects(data.Value("items")) {
		if point, ok := b.forkPoints[strOr(it.Value("id"))]; ok && (it.Value("type") == "message" || it.Value("type") == "error") {
			if point.key == "" {
				point.key = point.token(b.forkSession, it)
				b.forkPoints[strOr(it.Value("id"))] = point
			}
			it = it.Copy().Set("fork_at", point.key)
		}
		items = append(items, it)
	}
	return data.Copy().Set("items", items)
}

func (m *Manager) resolveForkPoint(s *Session, token string) (*forkPoint, error) {
	id, _, ok := strings.Cut(token, ".")
	if !ok || len(token) > 64 {
		return nil, serr("invalid message fork point", 400, "")
	}
	m.mu.Lock()
	in := transcriptInputLocked(s)
	in.Status = strOr(s.Meta.Value("status"))
	in.Error = strOr(s.Meta.Value("error"))
	m.mu.Unlock()
	cache := m.transcriptCacheFor(s.ID)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	m.syncCacheLocked(cache, s, in, "")
	data := cache.b.finalize(in)
	for _, it := range objects(data.Value("items")) {
		if it.Value("id") != id {
			continue
		}
		p, ok := cache.b.forkPoints[id]
		if ok && p.token(s.ID, it) == token {
			if images, ok := it.Value("images").([]any); ok {
				p.images = append([]any{}, images...)
			}
			return &p, nil
		}
		break
	}
	return nil, serr("the selected message changed; refresh the conversation and select it again", 409, "")
}

func (p *forkPoint) includesSupplement(line string) bool {
	record, ok := parseObject(line)
	if !ok {
		return false
	}
	if record.Has("context") {
		offset, ok := pyIntValue(record.Value("input_end"))
		return ok && offset <= p.end[0]
	}
	before, ok := pyIntValue(record.Value("before_event"))
	if !ok {
		return false
	}
	idx := 0
	if record.Value("stream") == "stderr" {
		idx = 1
	}
	return before < p.end[idx]
}
