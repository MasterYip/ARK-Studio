package org

import (
	"context"
	"encoding/json"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

// assistantChatSchema stores each user's unified ARK Assistant session across
// all projects (T-0415). Ephemeral features (AI search, Inbox triage, scheduled
// tasks, plugin chat) never read or write this table.
const assistantChatSchema = `
CREATE TABLE IF NOT EXISTS assistant_chat_messages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user TEXT NOT NULL,
    at TEXT NOT NULL,
    role TEXT NOT NULL,
    content TEXT NOT NULL,
    tools_json TEXT NOT NULL DEFAULT '[]',
    meta_json TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX IF NOT EXISTS idx_assistant_chat_user_id ON assistant_chat_messages(user, id);
`

func decodeChatTools(raw string) []any {
	if raw == "" {
		return []any{}
	}
	v, err := pyjson.Loads(raw)
	if err != nil {
		return []any{}
	}
	if list, ok := v.([]any); ok {
		return list
	}
	return []any{}
}

func decodeChatMeta(raw string) *pyjson.Object {
	if raw == "" {
		return pyjson.NewObject()
	}
	v, err := pyjson.Loads(raw)
	if err != nil {
		return pyjson.NewObject()
	}
	if obj, ok := v.(*pyjson.Object); ok {
		return obj
	}
	return pyjson.NewObject()
}

func encodeChatJSON(v any, fallback string) string {
	if v == nil {
		return fallback
	}
	if o, ok := v.(*pyjson.Object); ok {
		return string(pyjson.Dumps(o))
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return fallback
	}
	return string(raw)
}

func assistantChatUserKey(user string) string {
	return strings.TrimSpace(user)
}

// ChatHistory returns up to limit chronological messages for user's unified
// Assistant session (limit <= 0 returns all messages).
func (m *Manager) ChatHistory(ctx context.Context, user string, limit int) ([]*pyjson.Object, error) {
	if m == nil || m.DB == nil {
		return nil, nil
	}
	u := assistantChatUserKey(user)
	var rows []sqlitedb.Row
	err := m.DB.Read(ctx, func(q sqlitedb.Querier) error {
		var err error
		if limit > 0 {
			rows, err = sqlitedb.Query(ctx, q,
				"SELECT id, at, role, content, tools_json, meta_json, user FROM assistant_chat_messages WHERE user=? ORDER BY id DESC LIMIT ?",
				u, limit)
			for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
				rows[i], rows[j] = rows[j], rows[i]
			}
		} else {
			rows, err = sqlitedb.Query(ctx, q,
				"SELECT id, at, role, content, tools_json, meta_json, user FROM assistant_chat_messages WHERE user=? ORDER BY id ASC",
				u)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make([]*pyjson.Object, 0, len(rows))
	for _, r := range rows {
		out = append(out, pyjson.NewObject(
			"id", r.Int("id"),
			"at", r.Str("at"),
			"role", r.Str("role"),
			"content", r.Str("content"),
			"tools", decodeChatTools(r.Str("tools_json")),
			"meta", decodeChatMeta(r.Str("meta_json")),
			"user", r.Str("user"),
		))
	}
	return out, nil
}

// AddChat appends a message to user's unified Assistant session.
func (m *Manager) AddChat(ctx context.Context, user, role, content string, tools []any, meta *pyjson.Object) (*pyjson.Object, error) {
	if m == nil || m.DB == nil {
		return nil, nil
	}
	u := assistantChatUserKey(user)
	if tools == nil {
		tools = []any{}
	}
	if meta == nil {
		meta = pyjson.NewObject()
	}
	at := clock.UTCNow()
	toolsJSON := encodeChatJSON(tools, "[]")
	metaJSON := encodeChatJSON(meta, "{}")
	var id int64
	err := m.DB.Write(ctx, func(q sqlitedb.Querier) error {
		res, err := q.ExecContext(ctx,
			"INSERT INTO assistant_chat_messages(user, at, role, content, tools_json, meta_json) VALUES (?,?,?,?,?,?)",
			u, at, role, content, toolsJSON, metaJSON)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	}, nil)
	if err != nil {
		return nil, err
	}
	return pyjson.NewObject(
		"id", id,
		"at", at,
		"role", role,
		"content", content,
		"tools", tools,
		"meta", meta,
		"user", u,
	), nil
}

// ImportLegacyChat seeds user's unified Assistant session from existing project
// chat rows once (only when the unified session currently has 0 messages).
func (m *Manager) ImportLegacyChat(ctx context.Context, user string, legacy []*pyjson.Object) error {
	if m == nil || m.DB == nil || len(legacy) == 0 {
		return nil
	}
	u := assistantChatUserKey(user)
	return m.DB.Write(ctx, func(q sqlitedb.Querier) error {
		row, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT COUNT(*) AS n FROM assistant_chat_messages WHERE user=?", u)
		if err != nil {
			return err
		}
		if ok && row.Int("n") > 0 {
			return nil
		}
		for _, item := range legacy {
			if item == nil {
				continue
			}
			at := pyjson.Str(item.Value("at"))
			if at == "" {
				at = clock.UTCNow()
			}
			role := pyjson.Str(item.Value("role"))
			content := pyjson.Str(item.Value("content"))
			toolsJSON := encodeChatJSON(item.Value("tools"), "[]")
			metaJSON := encodeChatJSON(item.Value("meta"), "{}")
			if _, err := q.ExecContext(ctx,
				"INSERT INTO assistant_chat_messages(user, at, role, content, tools_json, meta_json) VALUES (?,?,?,?,?,?)",
				u, at, role, content, toolsJSON, metaJSON); err != nil {
				return err
			}
		}
		return nil
	}, nil)
}

// ClearChat deletes all messages in user's unified Assistant session.
func (m *Manager) ClearChat(ctx context.Context, user string) (int64, error) {
	if m == nil || m.DB == nil {
		return 0, nil
	}
	u := assistantChatUserKey(user)
	var n int64
	err := m.DB.Write(ctx, func(q sqlitedb.Querier) error {
		res, err := q.ExecContext(ctx, "DELETE FROM assistant_chat_messages WHERE user=?", u)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	}, nil)
	return n, err
}
