// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"fmt"
	"unicode/utf8"

	"arkstudio/go/internal/api"
	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
)

// sanitizeStoredChat guards persisted assistant chat rows against oversized or
// degenerated payloads (T-0674): collapses trailing repetition first and then
// truncates to chat.MaxStoredChatRunes with a visible notice + metadata flags.
func sanitizeStoredChat(role, content string, meta *pyjson.Object) (string, *pyjson.Object) {
	if role != "assistant" {
		return content, meta
	}
	origRunes := utf8.RuneCountInString(content)
	if origRunes <= chat.MaxStoredChatRunes {
		return content, meta
	}
	out := content
	collapsed, changed := chat.CollapseTrailingRepetition(out)
	if changed {
		out = collapsed
	}
	if utf8.RuneCountInString(out) > chat.MaxStoredChatRunes {
		notice := fmt.Sprintf("\n\n[消息过长已截断，原长 %d 字符]", origRunes)
		out, _ = chat.TruncateWithNotice(out, chat.MaxStoredChatRunes, notice)
	} else if changed {
		repNotice := fmt.Sprintf("\n\n[重复内容已折叠，原长 %d 字符]", origRunes)
		if utf8.RuneCountInString(out)+utf8.RuneCountInString(repNotice) <= chat.MaxStoredChatRunes {
			out += repNotice
		} else {
			out, _ = chat.TruncateWithNotice(out, chat.MaxStoredChatRunes, repNotice)
		}
	}
	if meta == nil {
		meta = pyjson.NewObject()
	}
	meta.Set("truncated", true).Set("original_chars", int64(origRunes))
	return out, meta
}

// sanitizeDeliveredChat protects GET /api/chat responses from historical dirty
// oversized rows without mutating the database (T-0674).
func sanitizeDeliveredChat(m *pyjson.Object) {
	if m == nil {
		return
	}
	raw := m.Value("content")
	if !pyjson.Truthy(raw) {
		return
	}
	content := pyjson.Str(raw)
	origRunes := utf8.RuneCountInString(content)
	if origRunes <= chat.MaxDeliveredChatRunes {
		return
	}
	out := content
	collapsed, changed := chat.CollapseTrailingRepetition(out)
	if changed {
		out = collapsed
	}
	if utf8.RuneCountInString(out) > chat.MaxDeliveredChatRunes {
		notice := fmt.Sprintf("\n\n[消息过长已截断显示，原长 %d 字符]", origRunes)
		out, _ = chat.TruncateWithNotice(out, chat.MaxDeliveredChatRunes, notice)
	} else if changed {
		repNotice := fmt.Sprintf("\n\n[重复内容已折叠显示，原长 %d 字符]", origRunes)
		if utf8.RuneCountInString(out)+utf8.RuneCountInString(repNotice) <= chat.MaxDeliveredChatRunes {
			out += repNotice
		} else {
			out, _ = chat.TruncateWithNotice(out, chat.MaxDeliveredChatRunes, repNotice)
		}
	}
	m.Set("content", out)
	meta, ok := m.Value("meta").(*pyjson.Object)
	if !ok || meta == nil {
		meta = pyjson.NewObject()
		m.Set("meta", meta)
	}
	meta.Set("display_truncated", true)
	if prev, ok := meta.Value("original_chars").(int64); !ok || prev < int64(origRunes) {
		meta.Set("original_chars", int64(origRunes))
	}
}

// applyGuardMeta propagates repetition_guard and answer_truncated flags from a
// chat.Env Run/Stream result into persisted/returned message metadata.
func applyGuardMeta(meta, result *pyjson.Object) {
	if meta == nil || result == nil {
		return
	}
	if pyjson.Truthy(result.Value("repetition_guard")) {
		meta.Set("repetition_guard", true)
	}
	if pyjson.Truthy(result.Value("answer_truncated")) {
		meta.Set("answer_truncated", true)
	}
}

func resultMessageText(result *pyjson.Object) string {
	if result == nil {
		return ""
	}
	if v := result.Value("message"); pyjson.Truthy(v) {
		return pyjson.Str(v)
	}
	return ""
}

func writeStreamError(c api.Ctx, err error) error {
	writeLine, stopPing := startNDJSONWriter(c)
	defer stopPing()
	writeLine(pyjson.DumpsASCII(pyjson.NewObject("type", "error", "message", pyStr(err))))
	return nil
}
