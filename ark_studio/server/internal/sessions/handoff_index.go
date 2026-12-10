// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"
)

type historyMessage struct {
	offset     int64
	role, text string
}

type indexEvent struct {
	Type, Kind, Role, Event, Line, Text     string
	Message, Payload, Item, Content, Result json.RawMessage
	TurnOrigin, RowSource                   string
	IsMeta, IsSidechain                     bool
}

func textContent(data json.RawMessage) string {
	var plain string
	if len(data) == 0 {
		return ""
	}
	if data[0] == '"' && json.Unmarshal(data, &plain) == nil {
		return plain
	}
	var blocks []struct{ Type, Text string }
	if json.Unmarshal(data, &blocks) != nil {
		return ""
	}
	var text []string
	for _, b := range blocks {
		switch b.Type {
		case "text", "input_text", "output_text":
			text = append(text, b.Text)
		}
	}
	return strings.Join(text, " ")
}

// This index only includes recognized conversation messages. Skip reasoning,
// nested tool results, images, metadata and provider bookkeeping.
func historyMessageText(raw []byte, depth int) (string, string) {
	raw = bytes.TrimSpace(raw)
	if depth > 3 || len(raw) == 0 || raw[0] != '{' {
		return "", ""
	}
	var e indexEvent
	if json.Unmarshal(raw, &e) != nil {
		return "", ""
	}
	if e.IsMeta || e.IsSidechain || e.RowSource == "harness" || e.TurnOrigin == "task_notification" || e.TurnOrigin == "peer" {
		return "", ""
	}
	if e.Kind == "input" {
		return "user", stripInputMarker(e.Line)
	}
	if e.Line != "" {
		return historyMessageText([]byte(e.Line), depth+1)
	}
	if e.Type == "event_msg" || e.Type == "response_item" {
		return historyMessageText(e.Payload, depth+1)
	}
	if e.Type == "item.completed" {
		return historyMessageText(e.Item, depth+1)
	}
	if (e.Type == "user" || e.Type == "assistant") && len(e.Message) > 0 {
		var m indexEvent
		if json.Unmarshal(e.Message, &m) == nil {
			return e.Type, textContent(m.Content)
		}
	}
	switch e.Type {
	case "user_message":
		return "user", textContent(e.Message)
	case "agent_message":
		if e.Text != "" {
			return "assistant", e.Text
		}
		return "assistant", textContent(e.Message)
	case "message":
		if e.Role == "user" || e.Role == "assistant" {
			if e.Text != "" {
				return e.Role, e.Text
			}
			return e.Role, textContent(e.Content)
		}
	case "final", "text":
		if e.Text != "" {
			return "assistant", e.Text
		}
	}
	if e.Event == "result" && len(e.Result) > 0 {
		var r struct{ Response string }
		if json.Unmarshal(e.Result, &r) == nil {
			return "assistant", r.Response
		}
	}
	return "", ""
}

func indexExcerpt(text string) string {
	if _, rest, ok := strings.Cut(text, "</chat-history-summary>"); ok && strings.TrimSpace(rest) != "" {
		text = rest
	}
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "<task-notification>") || strings.HasPrefix(text, "<system-reminder>") || text == "[Request interrupted by user]" || strings.HasPrefix(text, "[Image: source:") {
		return ""
	}
	words := strings.Fields(text)
	kept := words[:0]
	for _, word := range words {
		if strings.HasPrefix(word, "data:") || len(word) > 120 && strings.IndexFunc(word, func(r rune) bool {
			return r > 127 || !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789+/=_-", r)
		}) < 0 {
			continue
		}
		kept = append(kept, word)
	}
	text = strings.Join(kept, " ")
	if utf8.RuneCountInString(text) > 200 {
		r := []rune(text)
		text = string(r[:120]) + " … " + string(r[len(r)-65:])
	}
	return text
}

// Each excerpt points to its original byte offset in both the local snapshot
// and the paged API. Sample across the whole history and retain the most
// recent requests and replies independently. A giant single tool/image
// record is skipped without allocating it.
func handoffIndex(src io.Reader, size int64) (string, error) {
	const bucketCount = 8
	var sampled [bucketCount]*historyMessage
	var recentUser, recentAssistant []historyMessage
	r := bufio.NewReaderSize(src, 256*1024)
	var offset, start int64
	var oversize bool
	for {
		buf, err := r.ReadSlice('\n')
		offset += int64(len(buf))
		if err == bufio.ErrBufferFull {
			oversize = true
			continue
		}
		if err != nil && err != io.EOF {
			return "", err
		}
		if !oversize {
			role, text := historyMessageText(buf, 0)
			if role != "" {
				if excerpt := indexExcerpt(text); excerpt != "" {
					m := historyMessage{start, role, excerpt}
					i := min(int(start*bucketCount/max(size, 1)), bucketCount-1)
					if sampled[i] == nil {
						sampled[i] = &m
					}
					if role == "user" {
						recentUser = append(recentUser, m)
						recentUser = recentUser[max(0, len(recentUser)-6):]
					} else {
						recentAssistant = append(recentAssistant, m)
						recentAssistant = recentAssistant[max(0, len(recentAssistant)-3):]
					}
				}
			}
		}
		oversize = false
		start = offset
		if err == io.EOF {
			break
		}
	}
	all := map[int64]historyMessage{}
	for _, p := range sampled {
		if p != nil {
			all[p.offset] = *p
		}
	}
	for _, m := range append(recentUser, recentAssistant...) {
		all[m.offset] = m
	}
	if len(all) == 0 {
		return "", nil
	}
	points := make([]int64, 0, len(all))
	for offset := range all {
		points = append(points, offset)
	}
	sort.Slice(points, func(i, j int) bool { return points[i] < points[j] })
	var b strings.Builder
	b.WriteString("Selected conversation messages (byte offset, speaker, excerpt):\n")
	for _, at := range points {
		m := all[at]
		fmt.Fprintf(&b, "[%d] %s: %s\n", at, m.role, m.text)
	}
	return b.String(), nil
}
