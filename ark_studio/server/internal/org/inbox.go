// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

// The personal Inbox (Go only, 2026-11-28): things pushed to ARK from
// outside (InfoHub, a chat bot, a script) wait here until the person files
// them into a project.  An inbox item is not part of any project graph; the
// Assistant proposes a project, parent and line for it, and the person
// accepts (the server then creates the unit), edits or rejects it.
//
// Inbox push tokens (arki_...) are a separate credential from the personal
// agent tokens (arka_...): they live in their own table, never pass the agent
// token checks, and can only create inbox items and read the status of the
// items they created.  Stored as SHA-256 hashes; the secret is shown once.
//
// Tables (org.sqlite3, additive):
//
//	inbox_tokens  one row per push token
//	inbox_items   one row per pushed item (per user; optional target project)
//	inbox_prefs   per-user triage settings (auto-apply)

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/sqlitedb"
)

const inboxSchema = `CREATE TABLE IF NOT EXISTS inbox_tokens(
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL,
  label TEXT NOT NULL DEFAULT '',
  token_hash TEXT NOT NULL UNIQUE,
  prefix TEXT NOT NULL DEFAULT '',
  project_id TEXT,
  created_at TEXT NOT NULL,
  last_used_at TEXT,
  revoked_at TEXT
);
CREATE INDEX IF NOT EXISTS inbox_tokens_user ON inbox_tokens(user_id, revoked_at);
CREATE TABLE IF NOT EXISTS inbox_items(
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL,
  token_id TEXT,
  project_id TEXT,
  title TEXT NOT NULL,
  body TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL DEFAULT 'note',
  source TEXT NOT NULL DEFAULT '',
  source_ref TEXT NOT NULL DEFAULT '',
  source_url TEXT NOT NULL DEFAULT '',
  channel TEXT NOT NULL DEFAULT '',
  sender TEXT NOT NULL DEFAULT '',
  due_at TEXT,
  tags_json TEXT NOT NULL DEFAULT '[]',
  meta_json TEXT NOT NULL DEFAULT '{}',
  idempotency_key TEXT,
  status TEXT NOT NULL DEFAULT 'pending',
  proposal_json TEXT,
  filed_project TEXT,
  filed_uid TEXT,
  decided_by TEXT,
  decided_at TEXT,
  note TEXT NOT NULL DEFAULT '',
  received_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  seen_at TEXT
);
CREATE INDEX IF NOT EXISTS inbox_items_user ON inbox_items(user_id, status, received_at);
CREATE INDEX IF NOT EXISTS inbox_items_token ON inbox_items(token_id, received_at);
CREATE UNIQUE INDEX IF NOT EXISTS inbox_items_idem ON inbox_items(user_id, idempotency_key) WHERE idempotency_key IS NOT NULL;
CREATE TABLE IF NOT EXISTS inbox_prefs(
  user_id TEXT PRIMARY KEY,
  auto_apply INTEGER NOT NULL DEFAULT 0,
  threshold REAL NOT NULL DEFAULT 0.80,
  updated_at TEXT NOT NULL
);`

// inboxColumns are added to an older inbox_items table.
var inboxColumns = [][2]string{{"delivery_json", "TEXT"}, {"guidance_json", "TEXT"}}

// migrateInbox adds the columns of newer versions to inbox_items.
func migrateInbox(ctx context.Context, db *sqlitedb.DB) error {
	return db.Write(ctx, func(q sqlitedb.Querier) error {
		rows, err := sqlitedb.Query(ctx, q, "PRAGMA table_info(inbox_items)")
		if err != nil {
			return err
		}
		have := map[string]bool{}
		for _, r := range rows {
			have[r.Str("name")] = true
		}
		for _, col := range inboxColumns {
			if !have[col[0]] {
				if _, err := q.ExecContext(ctx, "ALTER TABLE inbox_items ADD COLUMN "+col[0]+" "+col[1]); err != nil {
					return err
				}
			}
		}
		// Preserve existing people's effective threshold when the default for
		// newly created accounts changes. The marker and preferences commit together.
		result, err := q.ExecContext(ctx, "INSERT OR IGNORE INTO meta(key,value) VALUES('inbox_default_080','1')")
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil || changed == 0 {
			return err
		}
		_, err = q.ExecContext(ctx, "INSERT OR IGNORE INTO inbox_prefs(user_id,auto_apply,threshold,updated_at) SELECT id,1,0.85,? FROM users", clock.UTCNow())
		return err
	}, nil)
}

// InboxTokenPrefix marks an Inbox push token.
const InboxTokenPrefix = "arki_"

// Inbox limits.
const (
	InboxMaxTitle   = 200
	InboxMaxBody    = 20000
	InboxMaxTags    = 10
	InboxMaxTag     = 60
	InboxMaxMeta    = 4096
	InboxMaxTokens  = 10 // live push tokens per person
	InboxPerMinute  = 30 // items per token and minute
	InboxPerDay     = 1000
	InboxMaxRequest = 64 << 10
)

// InboxKinds are the accepted item kinds and the unit type each files as.
var InboxKinds = map[string]string{
	"task": "task", "idea": "idea", "note": "note", "question": "question", "event": "milestone",
	"decision": "decision", "link": "resource", "resource": "resource",
}

// InboxStatuses: pending (new), proposed (the Assistant suggested where it
// goes), filed (a unit was created), rejected.
var InboxStatuses = map[string]bool{"pending": true, "proposed": true, "filed": true, "rejected": true}

func inboxErr(status int, message, code string) error { return &Error{status, message, code} }

func inboxHash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// ---------------------------------------------------------------- tokens

func inboxTokenPublic(r sqlitedb.Row) *pyjson.Object {
	return pyjson.NewObject("id", r.Get("id"), "label", r.Str("label"), "prefix", r.Str("prefix"),
		"project", nilIfBlank(r.Str("project_id")), "created_at", r.Get("created_at"), "last_used_at", r.Get("last_used_at"))
}

func nilIfBlank(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// ListInboxTokens lists a person's live push tokens.
func (m *Manager) ListInboxTokens(ctx context.Context, username string) (*pyjson.Object, error) {
	user, err := m.userOrError(ctx, username)
	if err != nil {
		return nil, err
	}
	rows, err := m.rows(ctx, "SELECT * FROM inbox_tokens WHERE user_id=? AND revoked_at IS NULL ORDER BY created_at DESC, id", user.Str("id"))
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, r := range rows {
		out = append(out, inboxTokenPublic(r))
	}
	return pyjson.NewObject("tokens", out, "limits", pyjson.NewObject("per_minute", int64(InboxPerMinute),
		"per_day", int64(InboxPerDay), "max_body_bytes", int64(InboxMaxRequest))), nil
}

// CreateInboxToken mints a push token; the secret is in the reply only.
// projectID (optional) is the project items go to when the sender names
// none; the caller checks the person may write it.
func (m *Manager) CreateInboxToken(ctx context.Context, username, label, projectID string) (*pyjson.Object, error) {
	user, err := m.userOrError(ctx, username)
	if err != nil {
		return nil, err
	}
	label = pytext.Prefix(strings.Join(strings.FieldsFunc(label, pytext.IsSpace), " "), maxTokenLabel)
	if label == "" {
		label = "Inbox"
	}
	secret := InboxTokenPrefix + rnd.URLSafe("inbox_tokens", 30)
	id := "itk_" + rnd.Hex("inbox_tokens", 8)
	now := clock.UTCNow()
	prefix := secret[:len(InboxTokenPrefix)+4]
	err = m.DB.Write(ctx, func(q sqlitedb.Querier) error {
		row, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT COUNT(*) AS n FROM inbox_tokens WHERE user_id=? AND revoked_at IS NULL", user.Str("id"))
		if err != nil {
			return err
		}
		if ok && row.Int("n") >= InboxMaxTokens {
			return inboxErr(409, "You already have the maximum number of Inbox push tokens. Revoke one first.", "INBOX_TOKEN_LIMIT")
		}
		_, err = q.ExecContext(ctx, "INSERT INTO inbox_tokens(id,user_id,label,token_hash,prefix,project_id,created_at) VALUES(?,?,?,?,?,?,?)",
			id, user.Str("id"), label, inboxHash(secret), prefix, nilIfBlank(projectID), now)
		return err
	}, nil)
	if err != nil {
		return nil, err
	}
	if err := m.Log(ctx, user.Str("id"), "personal.inbox_token.create", projectID, pyjson.NewObject("token", id, "label", label)); err != nil {
		return nil, err
	}
	list, err := m.ListInboxTokens(ctx, username)
	if err != nil {
		return nil, err
	}
	item := pyjson.NewObject("id", id, "label", label, "prefix", prefix, "project", nilIfBlank(projectID), "created_at", now, "last_used_at", nil)
	return list.Set("token", secret).Set("item", item), nil
}

// RevokeInboxToken revokes one of the person's push tokens.
func (m *Manager) RevokeInboxToken(ctx context.Context, username, tokenID string) (*pyjson.Object, error) {
	user, err := m.userOrError(ctx, username)
	if err != nil {
		return nil, err
	}
	n, err := m.execCount(ctx, "UPDATE inbox_tokens SET revoked_at=? WHERE id=? AND user_id=? AND revoked_at IS NULL",
		clock.UTCNow(), tokenID, user.Str("id"))
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, inboxErr(404, "Inbox push token not found", "INBOX_TOKEN_NOT_FOUND")
	}
	if err := m.Log(ctx, user.Str("id"), "personal.inbox_token.revoke", "", pyjson.NewObject("token", tokenID)); err != nil {
		return nil, err
	}
	list, err := m.ListInboxTokens(ctx, username)
	if err != nil {
		return nil, err
	}
	return list.Set("revoked", true), nil
}

// InboxToken is an authenticated push token.
type InboxToken struct {
	ID, UserID, Username, Label, ProjectID string
}

// AuthenticateInboxToken checks a push token: live, of an enabled user who,
// when accounts is set, is still a member of the organisation.
func (m *Manager) AuthenticateInboxToken(ctx context.Context, secret string, accounts bool) (InboxToken, bool, error) {
	if !strings.HasPrefix(secret, InboxTokenPrefix) || len(secret) > 200 {
		return InboxToken{}, false, nil
	}
	row, ok, err := m.row(ctx, "SELECT * FROM inbox_tokens WHERE token_hash=?", inboxHash(secret))
	if err != nil || !ok || pyjson.Truthy(row.Get("revoked_at")) {
		return InboxToken{}, false, err
	}
	user, ok, err := m.UserByID(ctx, row.Str("user_id"))
	if err != nil || !ok || pyjson.Truthy(user.Get("disabled")) {
		return InboxToken{}, false, err
	}
	if accounts {
		if _, member, err := m.Membership(ctx, user.Str("id"), m.OrgID(ctx)); err != nil || !member {
			return InboxToken{}, false, err
		}
	}
	now := clock.Now()
	if last, ok := parseISO(row.Str("last_used_at")); !ok || float64(now.Unix())-last >= 60 {
		_ = m.exec(ctx, "UPDATE inbox_tokens SET last_used_at=? WHERE id=?", clock.Format(now), row.Str("id"))
	}
	return InboxToken{ID: row.Str("id"), UserID: user.Str("id"), Username: user.Str("username"),
		Label: row.Str("label"), ProjectID: row.Str("project_id")}, true, nil
}

// ---------------------------------------------------------------- items

// InboxInput is a validated item.
type InboxInput struct {
	Title, Body, Kind, Source, SourceRef, SourceURL, Channel, Sender string
	DueAt, ProjectID, IdemKey                                        string
	Tags                                                             []string
	Meta                                                             *pyjson.Object
}

func inboxText(v any, field string, max int, required bool) (string, error) {
	if v == nil {
		if required {
			return "", inboxErr(400, field+" is required", "INBOX_INVALID")
		}
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", inboxErr(400, field+" must be a string", "INBOX_INVALID")
	}
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if required && s == "" {
		return "", inboxErr(400, field+" is required", "INBOX_INVALID")
	}
	if utf8.RuneCountInString(s) > max {
		return "", inboxErr(400, field+" is longer than "+itoa(max)+" characters", "INBOX_INVALID")
	}
	return s, nil
}

func itoa(n int) string { return pyjson.Str(int64(n)) }

// singleLine folds whitespace (titles, names).
func singleLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// ParseInboxInput validates a pushed item (the JSON body of POST
// /api/inbox/v1/items).  Secret checks are the caller's.
func ParseInboxInput(body *pyjson.Object) (InboxInput, error) {
	var in InboxInput
	var err error
	if in.Title, err = inboxText(body.Value("title"), "title", InboxMaxTitle, true); err != nil {
		return in, err
	}
	in.Title = singleLine(in.Title)
	if in.Body, err = inboxText(body.Value("body"), "body", InboxMaxBody, false); err != nil {
		return in, err
	}
	kind, err := inboxText(body.Value("kind"), "kind", 20, false)
	if err != nil {
		return in, err
	}
	kind = strings.ToLower(kind)
	switch kind {
	case "":
		kind = "note"
	case "todo":
		kind = "task"
	case "topic":
		kind = "idea"
	}
	if _, ok := InboxKinds[kind]; !ok {
		return in, inboxErr(400, "kind must be one of task, idea, note, question, event, decision, link, resource", "INBOX_INVALID")
	}
	in.Kind = kind
	fields := []struct {
		dst  *string
		name string
		max  int
	}{{&in.Source, "source", 40}, {&in.SourceRef, "source_ref", 300}, {&in.SourceURL, "source_url", 1000},
		{&in.Channel, "channel", 200}, {&in.Sender, "sender", 120}, {&in.ProjectID, "project", 120},
		{&in.IdemKey, "idempotency_key", 200}}
	for _, f := range fields {
		if *f.dst, err = inboxText(body.Value(f.name), f.name, f.max, false); err != nil {
			return in, err
		}
		if f.name != "source_ref" && f.name != "idempotency_key" {
			*f.dst = singleLine(*f.dst)
		}
	}
	in.Source = strings.ToLower(in.Source)
	if in.Source == "" {
		in.Source = "api"
	}
	if in.SourceURL != "" {
		low := strings.ToLower(in.SourceURL)
		if !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "http://") {
			return in, inboxErr(400, "source_url must be an http or https link", "INBOX_INVALID")
		}
	}
	due, err := inboxText(body.Value("due_at"), "due_at", 40, false)
	if err != nil {
		return in, err
	}
	if due != "" {
		day := due
		if len(day) >= 10 {
			day = day[:10]
		}
		if _, err := time.Parse("2006-01-02", day); err != nil {
			return in, inboxErr(400, "due_at must be an ISO 8601 date such as 2026-12-01", "INBOX_INVALID")
		}
		in.DueAt = day
	}
	if raw := body.Value("tags"); raw != nil {
		list, ok := raw.([]any)
		if !ok {
			return in, inboxErr(400, "tags must be a list of strings", "INBOX_INVALID")
		}
		if len(list) > InboxMaxTags {
			return in, inboxErr(400, "at most 10 tags", "INBOX_INVALID")
		}
		for _, t := range list {
			s, ok := t.(string)
			if !ok {
				return in, inboxErr(400, "tags must be a list of strings", "INBOX_INVALID")
			}
			s = singleLine(s)
			if utf8.RuneCountInString(s) > InboxMaxTag {
				return in, inboxErr(400, "a tag is longer than 60 characters", "INBOX_INVALID")
			}
			if s != "" {
				in.Tags = append(in.Tags, s)
			}
		}
	}
	if raw := body.Value("meta"); raw != nil {
		o, ok := raw.(*pyjson.Object)
		if !ok {
			return in, inboxErr(400, "meta must be an object", "INBOX_INVALID")
		}
		if len(pyjson.Dumps(o)) > InboxMaxMeta {
			return in, inboxErr(400, "meta is larger than 4 KB", "INBOX_INVALID")
		}
		in.Meta = o
	}
	if in.IdemKey == "" && in.SourceRef != "" {
		in.IdemKey = in.Source + ":" + in.SourceRef
	}
	return in, nil
}

// InboxTexts are the strings of an item a secret check reads.
func (in InboxInput) InboxTexts() []string {
	out := []string{in.Title, in.Body, in.SourceURL, in.Channel, in.Sender, in.SourceRef}
	out = append(out, in.Tags...)
	if in.Meta != nil {
		out = append(out, string(pyjson.Dumps(in.Meta)))
	}
	return out
}

// InboxRecent counts the items a token created since `since`.
func (m *Manager) InboxRecent(ctx context.Context, tokenID, since string) (int64, error) {
	row, _, err := m.row(ctx, "SELECT COUNT(*) AS n FROM inbox_items WHERE token_id=? AND received_at>=?", tokenID, since)
	return row.Int("n"), err
}

// CreateInboxItem stores an item, or returns the existing one with the same
// idempotency key (duplicate true).
func (m *Manager) CreateInboxItem(ctx context.Context, userID, tokenID string, in InboxInput) (sqlitedb.Row, bool, error) {
	var out sqlitedb.Row
	dup := false
	err := m.DB.Write(ctx, func(q sqlitedb.Querier) error {
		if in.IdemKey != "" {
			row, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT * FROM inbox_items WHERE user_id=? AND idempotency_key=?", userID, in.IdemKey)
			if err != nil {
				return err
			}
			if ok {
				out, dup = row, true
				return nil
			}
		}
		id := "inb_" + rnd.Hex("inbox_items", 8)
		now := clock.UTCNow()
		tags := []any{}
		for _, t := range in.Tags {
			tags = append(tags, t)
		}
		meta := in.Meta
		if meta == nil {
			meta = pyjson.NewObject()
		}
		var idem, due any
		if in.IdemKey != "" {
			idem = in.IdemKey
		}
		if in.DueAt != "" {
			due = in.DueAt
		}
		if _, err := q.ExecContext(ctx, `INSERT INTO inbox_items(id,user_id,token_id,project_id,title,body,kind,source,source_ref,source_url,
			channel,sender,due_at,tags_json,meta_json,idempotency_key,status,received_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,'pending',?,?)`,
			id, userID, nilIfBlank(tokenID), nilIfBlank(in.ProjectID), in.Title, in.Body, in.Kind, in.Source, in.SourceRef, in.SourceURL,
			in.Channel, in.Sender, due, string(pyjson.Dumps(tags)), string(pyjson.Dumps(meta)), idem, now, now); err != nil {
			return err
		}
		row, _, err := sqlitedb.QueryOne(ctx, q, "SELECT * FROM inbox_items WHERE id=?", id)
		out = row
		return err
	}, nil)
	return out, dup, err
}

// InboxItem reads one item of a person ("" userID: any person).
func (m *Manager) InboxItem(ctx context.Context, userID, id string) (sqlitedb.Row, bool, error) {
	if userID == "" {
		return m.row(ctx, "SELECT * FROM inbox_items WHERE id=?", id)
	}
	return m.row(ctx, "SELECT * FROM inbox_items WHERE id=? AND user_id=?", id, userID)
}

// InboxFilter selects items of one person.
type InboxFilter struct {
	Statuses  []string
	ProjectID string
	Source    string
	Limit     int
}

// InboxItems lists a person's items, newest first.
func (m *Manager) InboxItems(ctx context.Context, userID string, f InboxFilter) ([]sqlitedb.Row, error) {
	query := "SELECT * FROM inbox_items WHERE user_id=?"
	args := []any{userID}
	if len(f.Statuses) > 0 {
		query += " AND status IN (" + strings.TrimSuffix(strings.Repeat("?,", len(f.Statuses)), ",") + ")"
		for _, s := range f.Statuses {
			args = append(args, s)
		}
	}
	if f.ProjectID != "" {
		query += " AND (project_id=? OR filed_project=?)"
		args = append(args, f.ProjectID, f.ProjectID)
	}
	if f.Source != "" {
		query += " AND source=?"
		args = append(args, f.Source)
	}
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 200
	}
	query += " ORDER BY received_at DESC, id DESC LIMIT " + itoa(f.Limit)
	return m.rows(ctx, query, args...)
}

// InboxCounts are a person's open (pending + proposed) and unseen items.
func (m *Manager) InboxCounts(ctx context.Context, userID string) (open, unseen int64, err error) {
	row, _, err := m.row(ctx, "SELECT COUNT(*) AS n, SUM(CASE WHEN seen_at IS NULL THEN 1 ELSE 0 END) AS u "+
		"FROM inbox_items WHERE user_id=? AND status IN ('pending','proposed')", userID)
	return row.Int("n"), row.Int("u"), err
}

// MarkInboxSeen marks every open item of a person seen.
func (m *Manager) MarkInboxSeen(ctx context.Context, userID string) error {
	return m.exec(ctx, "UPDATE inbox_items SET seen_at=? WHERE user_id=? AND seen_at IS NULL", clock.UTCNow(), userID)
}

// MarkInboxItemsSeen marks the listed items of a person read (at most 200).
func (m *Manager) MarkInboxItemsSeen(ctx context.Context, userID string, ids []string) error {
	if len(ids) > 200 {
		ids = ids[:200]
	}
	now := clock.UTCNow()
	for _, id := range ids {
		if err := m.exec(ctx, "UPDATE inbox_items SET seen_at=? WHERE id=? AND user_id=? AND seen_at IS NULL", now, id, userID); err != nil {
			return err
		}
	}
	return nil
}

// MarkInboxUnseen marks one item unread again; false when it is not there.
func (m *Manager) MarkInboxUnseen(ctx context.Context, userID, id string) (bool, error) {
	n, err := m.execCount(ctx, "UPDATE inbox_items SET seen_at=NULL WHERE id=? AND user_id=?", id, userID)
	return n > 0, err
}

// InboxSignature changes with every change to a person's items (a new,
// filed, rejected, removed, re-proposed, read or unread item): the event
// stream compares it to announce Inbox changes.
func (m *Manager) InboxSignature(ctx context.Context, userID string) (string, error) {
	row, _, err := m.row(ctx, "SELECT COUNT(*) AS n, COALESCE(MAX(updated_at),'') AS u, "+
		"SUM(CASE WHEN seen_at IS NULL THEN 1 ELSE 0 END) AS unseen, COALESCE(MAX(seen_at),'') AS s "+
		"FROM inbox_items WHERE user_id=?", userID)
	if err != nil {
		return "", err
	}
	return itoa(int(row.Int("n"))) + ":" + row.Str("u") + ":" + itoa(int(row.Int("unseen"))) + ":" + row.Str("s"), nil
}

// SetInboxProposal stores the Assistant's proposal of an open item.
func (m *Manager) SetInboxProposal(ctx context.Context, userID, id string, proposal *pyjson.Object) error {
	_, err := m.execCount(ctx, "UPDATE inbox_items SET proposal_json=?, status='proposed', updated_at=? "+
		"WHERE id=? AND user_id=? AND status IN ('pending','proposed')", string(pyjson.Dumps(proposal)), clock.UTCNow(), id, userID)
	return err
}

// FileInboxItem marks an item filed as uid in project (only from an open state).
func (m *Manager) FileInboxItem(ctx context.Context, userID, id, projectID, uid, by string) (bool, error) {
	now := clock.UTCNow()
	n, err := m.execCount(ctx, "UPDATE inbox_items SET status='filed', filed_project=?, filed_uid=?, decided_by=?, decided_at=?, updated_at=?, seen_at=COALESCE(seen_at,?) "+
		"WHERE id=? AND user_id=? AND status IN ('pending','proposed')", projectID, uid, by, now, now, now, id, userID)
	if err == nil && n > 0 {
		err = m.Log(ctx, userID, "inbox.file", projectID, pyjson.NewObject("item", id, "uid", uid, "by", by))
	}
	return n > 0, err
}

// SetInboxDelivery records where a filed item was sent (a session, a new
// session or an ARK message), shown with the filed item.
func (m *Manager) SetInboxDelivery(ctx context.Context, userID, id string, delivery *pyjson.Object) error {
	return m.exec(ctx, "UPDATE inbox_items SET delivery_json=?, updated_at=? WHERE id=? AND user_id=?",
		string(pyjson.Dumps(delivery)), clock.UTCNow(), id, userID)
}

// InboxMaxGuidance is the longest note a person adds when asking for a new
// proposal; InboxGuidanceKept is how many notes an item keeps.
const (
	InboxMaxGuidance  = 2000
	InboxGuidanceKept = 10
)

// AddInboxGuidance records a note the person wrote when asking for a new
// proposal of an open item (who, when, the note and the proposal it
// answers).  The triage reads the notes; the Inbox shows them.
func (m *Manager) AddInboxGuidance(ctx context.Context, userID, id, by, note string, previous *pyjson.Object) (bool, error) {
	note = strings.TrimSpace(strings.ReplaceAll(note, "\r\n", "\n"))
	if note == "" {
		return false, nil
	}
	if utf8.RuneCountInString(note) > InboxMaxGuidance {
		return false, inboxErr(400, "note is longer than "+itoa(InboxMaxGuidance)+" characters", "INBOX_INVALID")
	}
	done := false
	err := m.DB.Write(ctx, func(q sqlitedb.Querier) error {
		row, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT guidance_json FROM inbox_items WHERE id=? AND user_id=? AND status IN ('pending','proposed')", id, userID)
		if err != nil || !ok {
			return err
		}
		list := InboxGuidance(row.Str("guidance_json"))
		entry := pyjson.NewObject("by", by, "at", clock.UTCNow(), "note", note)
		if previous != nil {
			entry.Set("previous", previous)
		}
		list = append(list, entry)
		if len(list) > InboxGuidanceKept {
			list = list[len(list)-InboxGuidanceKept:]
		}
		out := make([]any, len(list))
		for i, o := range list {
			out[i] = o
		}
		if _, err := q.ExecContext(ctx, "UPDATE inbox_items SET guidance_json=?, updated_at=? WHERE id=? AND user_id=?",
			string(pyjson.Dumps(out)), clock.UTCNow(), id, userID); err != nil {
			return err
		}
		done = true
		return nil
	}, nil)
	if err == nil && done {
		err = m.Log(ctx, userID, "inbox.guidance", "", pyjson.NewObject("item", id, "by", by))
	}
	return done, err
}

// InboxGuidance reads the notes of an item (guidance_json), oldest first.
func InboxGuidance(raw string) []*pyjson.Object {
	if raw == "" {
		return nil
	}
	v, err := pyjson.Loads(raw)
	if err != nil {
		return nil
	}
	list, _ := v.([]any)
	var out []*pyjson.Object
	for _, x := range list {
		if o, ok := x.(*pyjson.Object); ok && pyjson.Str(o.Value("note")) != "" {
			out = append(out, o)
		}
	}
	return out
}

// RejectInboxItem rejects an open item.
func (m *Manager) RejectInboxItem(ctx context.Context, userID, id, by, note string, onlyUnrelated bool) (bool, error) {
	condition := ""
	if onlyUnrelated {
		condition = " AND json_extract(proposal_json,'$.unrelated')=1"
	}
	now := clock.UTCNow()
	n, err := m.execCount(ctx, "UPDATE inbox_items SET status='rejected', decided_by=?, decided_at=?, note=?, updated_at=?, seen_at=COALESCE(seen_at,?) "+
		"WHERE id=? AND user_id=? AND status IN ('pending','proposed')"+condition, by, now, pytext.Prefix(note, 500), now, now, id, userID)
	if err == nil && n > 0 {
		err = m.Log(ctx, userID, "inbox.reject", "", pyjson.NewObject("item", id))
	}
	return n > 0, err
}

// ReopenInboxItem puts a rejected item back into the open list.
func (m *Manager) ReopenInboxItem(ctx context.Context, userID, id string) (bool, error) {
	n, err := m.execCount(ctx, "UPDATE inbox_items SET status=CASE WHEN proposal_json IS NULL THEN 'pending' ELSE 'proposed' END, "+
		"decided_by=NULL, decided_at=NULL, updated_at=? WHERE id=? AND user_id=? AND status='rejected'", clock.UTCNow(), id, userID)
	return n > 0, err
}

// DeleteInboxItem removes a closed (filed or rejected) item for good.
func (m *Manager) DeleteInboxItem(ctx context.Context, userID, id string) (bool, error) {
	n, err := m.execCount(ctx, "DELETE FROM inbox_items WHERE id=? AND user_id=? AND status IN ('filed','rejected')", id, userID)
	return n > 0, err
}

// InboxMinThreshold is the lowest auto-apply threshold (the slider starts
// at 40%); InboxDefaultThreshold is the default.
const (
	InboxMinThreshold     = 0.4
	InboxDefaultThreshold = 0.80
)

// InboxPrefs are a person's triage settings.
type InboxPrefs struct {
	AutoApply bool    `json:"auto_apply"`
	Threshold float64 `json:"threshold"`
}

// GetInboxPrefs reads a person's settings.  Default: the Assistant files an
// item itself when it is sure (confidence >= 0.80), else it proposes.
func (m *Manager) GetInboxPrefs(ctx context.Context, userID string) (InboxPrefs, error) {
	row, ok, err := m.row(ctx, "SELECT * FROM inbox_prefs WHERE user_id=?", userID)
	if err != nil || !ok {
		return InboxPrefs{AutoApply: true, Threshold: InboxDefaultThreshold}, err
	}
	th, _ := row.Get("threshold").(float64)
	if th < InboxMinThreshold || th > 1 {
		th = InboxDefaultThreshold
	}
	return InboxPrefs{AutoApply: row.Int("auto_apply") == 1, Threshold: th}, nil
}

// SetInboxPrefs saves a person's settings.
func (m *Manager) SetInboxPrefs(ctx context.Context, userID string, p InboxPrefs) error {
	if p.Threshold != p.Threshold || p.Threshold < InboxMinThreshold || p.Threshold > 1 {
		return inboxErr(400, "threshold must be between 0.4 and 1", "INBOX_INVALID")
	}
	p.Threshold = math.Round(p.Threshold*100) / 100
	auto := 0
	if p.AutoApply {
		auto = 1
	}
	if err := m.exec(ctx, "INSERT INTO inbox_prefs(user_id,auto_apply,threshold,updated_at) VALUES(?,?,?,?) "+
		"ON CONFLICT(user_id) DO UPDATE SET auto_apply=excluded.auto_apply, threshold=excluded.threshold, updated_at=excluded.updated_at",
		userID, auto, p.Threshold, clock.UTCNow()); err != nil {
		return err
	}
	return m.Log(ctx, userID, "personal.inbox.prefs", "", pyjson.NewObject("auto_apply", p.AutoApply, "threshold", p.Threshold))
}

// InboxUsersWithOpen lists the users that have pending items (the triage loop).
func (m *Manager) InboxUsersWithOpen(ctx context.Context) ([]string, error) {
	rows, err := m.rows(ctx, "SELECT DISTINCT user_id FROM inbox_items WHERE status='pending'")
	out := []string{}
	for _, r := range rows {
		out = append(out, r.Str("user_id"))
	}
	return out, err
}

// InboxTokenLabel is the label of a push token ("" when unknown).
func (m *Manager) InboxTokenLabel(ctx context.Context, tokenID string) string {
	if tokenID == "" {
		return ""
	}
	row, ok, err := m.row(ctx, "SELECT label FROM inbox_tokens WHERE id=?", tokenID)
	if err != nil || !ok {
		return ""
	}
	return row.Str("label")
}
