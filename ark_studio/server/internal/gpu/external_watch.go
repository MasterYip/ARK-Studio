// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// external_watch.go implements third-party / external job watching in the
// unified ARK job queue (T-0936 / D-0784):
//   - execution_mode="external_watch": persists external cluster jobs (Inspire,
//     Slurm, K8s, cloud eval, custom webhooks) in the unified queue without
//     consuming local GPU/CPU/RAM slots or requiring gpu_servers.yaml.
//   - Single-job least-privilege webhook tokens ("cbsec_*") stored only as
//     SHA-256 hashes, verified in constant time, rate-limited per job,
//     irreversible once terminal, and immediately revoked on finish/cancel.
//   - Phase-transition ("started", "status_change") and queue-stall
//     ("queue_stall:<sec>") wake events persisted in notified_events_json so
//     server restarts never duplicate wake-ups.

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strconv"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/sqlitedb"
)

const (
	// ExecutionModeExternalWatch tracks an externally submitted/managed job
	// inside the unified queue without local placement or GPU slot allocation.
	ExecutionModeExternalWatch = "external_watch"

	// CallbackTokenPrefix marks single-job least-privilege webhook tokens.
	CallbackTokenPrefix = "cbsec_"

	// CallbackBodyLimitBytes caps external webhook callback JSON bodies.
	CallbackBodyLimitBytes = 64 * 1024

	// DefaultExternalPollIntervalS is the default per-job pull cadence when
	// an external_watch job binds an external_script adapter.
	DefaultExternalPollIntervalS = 45

	// MaxExternalTimeoutMinutes caps finite external_watch timeouts (7 days);
	// 0 means unlimited (no automatic timeout).
	MaxExternalTimeoutMinutes = 10080

	// CodeCallbackUnauthorized indicates a missing/invalid/revoked cbsec_* token.
	CodeCallbackUnauthorized = "QUEUE_CALLBACK_UNAUTHORIZED"
	// CodeCallbackConflict indicates a callback tried to mutate a terminal job.
	CodeCallbackConflict = "QUEUE_CALLBACK_CONFLICT"
	// CodeCallbackRateLimited indicates a job exceeded its callback rate budget.
	CodeCallbackRateLimited = "QUEUE_CALLBACK_RATE_LIMITED"
)

// JobEvent describes a non-terminal lifecycle transition or queue stall that
// matches a job's notify_on policy and should wake the target session/watcher.
type JobEvent struct {
	Event             string `json:"event"`               // "started" | "status_change" | "queue_stall"
	Rule              string `json:"rule"`                // matched notify_on rule, e.g. "queue_stall:3600"
	PrevStatus        string `json:"prev_status"`         // prior queue status
	Status            string `json:"status"`              // current queue status
	PrevExternalState string `json:"prev_external_state"` // prior provider-native status
	ExternalState     string `json:"external_state"`      // current provider-native status
	StatusDetail      string `json:"status_detail"`       // event/reason summary
	ElapsedS          int64  `json:"elapsed_s"`           // seconds since created_at
}

// IsExternalWatchBody reports whether a submission payload targets external_watch.
func IsExternalWatchBody(body *pyjson.Object) bool {
	if body == nil {
		return false
	}
	return pytext.Lower(pytext.Strip(orStr(body.Value("execution_mode"), ""))) == ExecutionModeExternalWatch
}

func validateProvider(raw any, fallback string) (string, error) {
	s := pytext.Lower(pytext.Strip(orStr(raw, "")))
	if s == "" {
		return fallback, nil
	}
	if len(s) > 32 {
		return "", qerr("provider must be at most 32 characters")
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return "", qerr("provider must use letters, digits, dot, dash or underscore")
		}
	}
	return s, nil
}

func validateExternalRef(raw any) (*pyjson.Object, error) {
	if raw == nil || raw == "" {
		return pyjson.NewObject(), nil
	}
	obj, ok := raw.(*pyjson.Object)
	if !ok || obj == nil {
		return nil, qerr("external_ref must be an object")
	}
	for _, k := range obj.Keys() {
		if cfgSecretField(k) {
			return nil, qerr("credential field " + pyjson.Repr(k) + " is not allowed in external_ref")
		}
		if s, isStr := obj.Value(k).(string); isStr && cfgHasControl(s) {
			return nil, qerr("external_ref." + k + " must not contain control characters")
		}
	}
	if len(pyjson.Dumps(obj)) > 8192 {
		return nil, qerr("external_ref must be at most 8192 bytes")
	}
	return obj, nil
}

func validateNotifyOn(raw any) ([]any, error) {
	if raw == nil || raw == "" {
		return []any{"terminal"}, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, qerr("notify_on must be a list of notification rules")
	}
	if len(list) > 16 {
		return nil, qerr("notify_on can have at most 16 entries")
	}
	out := make([]any, 0, len(list))
	seen := map[string]bool{}
	for _, item := range list {
		s, isStr := item.(string)
		if !isStr {
			return nil, qerr("notify_on entries must be strings")
		}
		rule := pytext.Lower(pytext.Strip(s))
		if rule == "" {
			continue
		}
		switch {
		case rule == "terminal" || rule == "started" || rule == "status_change":
		case strings.HasPrefix(rule, "queue_stall:"):
			secStr := strings.TrimPrefix(rule, "queue_stall:")
			sec, err := strconv.ParseInt(secStr, 10, 64)
			if err != nil || sec < 60 || sec > 604800 {
				return nil, qerr("queue_stall threshold must be between 60 and 604800 seconds")
			}
			rule = "queue_stall:" + strconv.FormatInt(sec, 10)
		default:
			return nil, qerr("unknown notify_on rule " + pyjson.Repr(rule) + " (allowed: terminal, started, status_change, queue_stall:<seconds>)")
		}
		if !seen[rule] {
			seen[rule] = true
			out = append(out, rule)
		}
	}
	if len(out) == 0 {
		out = append(out, "terminal")
	}
	return out, nil
}

func validateInitialExternalStatus(raw any) (string, error) {
	s := pytext.Lower(pytext.Strip(orStr(raw, "queued")))
	if s == "" {
		return "queued", nil
	}
	if s != "queued" && s != "running" {
		return "", qerr("initial_status must be 'queued' or 'running'")
	}
	return s, nil
}

func newCallbackToken() (rawToken, tokenHash string) {
	b := rnd.Bytes("cbsec", 32)
	rawToken = CallbackTokenPrefix + hexString(b)
	tokenHash = hashCallbackToken(rawToken)
	return rawToken, tokenHash
}

func hashCallbackToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func verifyCallbackToken(raw, storedHash string) bool {
	if !strings.HasPrefix(raw, CallbackTokenPrefix) || len(raw) < len(CallbackTokenPrefix)+32 {
		return false
	}
	if len(storedHash) != 64 {
		return false
	}
	got := hashCallbackToken(raw)
	return subtle.ConstantTimeCompare([]byte(got), []byte(storedHash)) == 1
}

type cbBucket struct {
	tokens float64
	last   time.Time
}

type callbackRateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*cbBucket
}

func (l *callbackRateLimiter) allow(jobID string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.buckets == nil {
		l.buckets = map[string]*cbBucket{}
	}
	b, ok := l.buckets[jobID]
	if !ok {
		l.buckets[jobID] = &cbBucket{tokens: 9, last: now}
		return true
	}
	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * 1.0 // 1 callback/sec sustained, burst 10
		if b.tokens > 10 {
			b.tokens = 10
		}
		b.last = now
	}
	if b.tokens < 1.0 {
		return false
	}
	b.tokens -= 1.0
	return true
}

func (q *Queue) allowCallback(jobID string) bool {
	return q.cbLimiter.allow(jobID, clock.Now())
}

func parseNotifiedEvents(raw string) map[string]bool {
	out := map[string]bool{}
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" {
		return out
	}
	obj, ok := pyjson.LoadsObject(raw)
	if !ok || obj == nil {
		return out
	}
	for _, k := range obj.Keys() {
		if pyjson.Truthy(obj.Value(k)) {
			out[k] = true
		}
	}
	return out
}

func encodeNotifiedEvents(m map[string]bool) string {
	o := pyjson.NewObject()
	for k, v := range m {
		if v {
			o.Set(k, true)
		}
	}
	return string(pyjson.Dumps(o))
}

func parseNotifyRules(raw string) []string {
	v, err := pyjson.Loads(raw)
	if err != nil {
		return []string{"terminal"}
	}
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s := pytext.Lower(pytext.Strip(pyjson.Str(item))); s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return []string{"terminal"}
	}
	return out
}

func hasNotifyRule(rules []string, want string) bool {
	for _, r := range rules {
		if r == want {
			return true
		}
	}
	return false
}

func collectTransitionEvents(rules []string, sent map[string]bool, prevStatus, newStatus, prevExtState, newExtState, statusDetail string, elapsedS int64) []JobEvent {
	var events []JobEvent
	// Terminal states are handled by NotifyFinished (gpu_job_done).
	if newStatus == "completed" || newStatus == "errored" || newStatus == "canceled" {
		return nil
	}
	if newStatus == "running" && prevStatus != "running" && hasNotifyRule(rules, "started") {
		if !sent["started"] {
			sent["started"] = true
			events = append(events, JobEvent{
				Event:             "started",
				Rule:              "started",
				PrevStatus:        prevStatus,
				Status:            newStatus,
				PrevExternalState: prevExtState,
				ExternalState:     newExtState,
				StatusDetail:      statusDetail,
				ElapsedS:          elapsedS,
			})
		}
	}
	statusChanged := newStatus != prevStatus || (newExtState != "" && newExtState != prevExtState)
	if statusChanged && hasNotifyRule(rules, "status_change") {
		key := "status_change:" + prevStatus + "|" + prevExtState + "->" + newStatus + "|" + newExtState
		if !sent[key] && len(sent) < 64 {
			sent[key] = true
			events = append(events, JobEvent{
				Event:             "status_change",
				Rule:              "status_change",
				PrevStatus:        prevStatus,
				Status:            newStatus,
				PrevExternalState: prevExtState,
				ExternalState:     newExtState,
				StatusDetail:      statusDetail,
				ElapsedS:          elapsedS,
			})
		}
	}
	return events
}

func (q *Queue) dispatchJobEvents(job *pyjson.Object, wake Wake, events []JobEvent) {
	if q.OnEvent == nil || wake.IsZero() || len(events) == 0 {
		return
	}
	for _, ev := range events {
		_ = q.OnEvent(job, wake, ev)
	}
}

func mergeExternalMetrics(extRefRaw string, rawMetrics any) (string, error) {
	if rawMetrics == nil {
		return extRefRaw, nil
	}
	metrics, ok := rawMetrics.(*pyjson.Object)
	if !ok || metrics == nil {
		return "", qerr("metrics must be an object")
	}
	for _, k := range metrics.Keys() {
		if cfgSecretField(k) {
			return "", qerr("credential field " + pyjson.Repr(k) + " is not allowed in metrics")
		}
	}
	base, ok := pyjson.LoadsObject(extRefRaw)
	if !ok || base == nil {
		base = pyjson.NewObject()
	}
	cur, _ := base.Value("metrics").(*pyjson.Object)
	if cur == nil {
		cur = pyjson.NewObject()
	}
	for _, k := range metrics.Keys() {
		cur.Set(k, metrics.Value(k))
	}
	base.Set("metrics", cur)
	encoded := string(pyjson.Dumps(base))
	if len(encoded) > 16384 {
		return "", qerr("external_ref with metrics exceeds 16384 bytes")
	}
	return encoded, nil
}

// ApplyExternalCallback ingests a single-job webhook status update authorized
// exclusively by its per-job cbsec_* bearer token.
func (q *Queue) ApplyExternalCallback(jobID, rawToken string, body *pyjson.Object) (*pyjson.Object, error) {
	if !validJobID(jobID) || !strings.HasPrefix(rawToken, CallbackTokenPrefix) {
		return nil, &QueueError{Msg: "invalid callback token", Status: 403}
	}
	if !q.allowCallback(jobID) {
		return nil, &QueueError{Msg: "callback rate limit exceeded", Status: 429}
	}
	if body == nil {
		body = pyjson.NewObject()
	}

	rawStatus := pytext.Lower(pytext.Strip(orStr(body.Value("status"), "")))
	if rawStatus != "" && rawStatus != "progress" && !jobStatuses[rawStatus] {
		return nil, qerr("status must be queued, running, progress, completed, errored or canceled")
	}
	var exitCode *int64
	if rawCode, ok := body.Get("exit_code"); ok && rawCode != nil && rawCode != "" {
		n, err := queueInt(rawCode, "exit_code", -65535, 65535, 0)
		if err != nil {
			return nil, err
		}
		exitCode = &n
	}
	extState := pytext.Prefix(strings.TrimSpace(strField(body, "external_state", "external_status")), 120)
	statusDetail := pytext.Prefix(strings.TrimSpace(strField(body, "status_detail", "detail", "message")), 500)
	errText := pytext.Prefix(strings.TrimSpace(strField(body, "error")), 500)
	logPath := pytext.Prefix(strings.TrimSpace(strField(body, "log_path")), 512)
	tailAppend := strings.TrimSpace(strField(body, "log_tail", "log"))
	gpuIDs := parseGPUIndices(body.Value("gpu_indices"))
	hasMetrics := body.Has("metrics") && body.Value("metrics") != nil

	var (
		outJob     *pyjson.Object
		wake       Wake
		events     []JobEvent
		ignored    bool
		becameDone bool
	)

	err := q.writeImmediate(func(ctx context.Context, tx sqlitedb.Querier) error {
		row, found, err := sqlitedb.QueryOne(ctx, tx, "SELECT * FROM gpu_jobs WHERE id=? LIMIT 1", jobID)
		if err != nil {
			return err
		}
		if !found || row.Str("execution_mode") != ExecutionModeExternalWatch {
			return &QueueError{Msg: "invalid callback token", Status: 403}
		}
		storedHash := row.Str("callback_token_hash")
		if !verifyCallbackToken(rawToken, storedHash) {
			return &QueueError{Msg: "invalid callback token", Status: 403}
		}
		if expStr := strings.TrimSpace(row.Str("callback_expires_at")); expStr != "" {
			if expAt, ok := parseISO(expStr); ok && clock.Now().After(expAt) {
				return &QueueError{Msg: "callback token has expired", Status: 403}
			}
		}

		curStatus := row.Str("status")
		if curStatus == "completed" || curStatus == "errored" || curStatus == "canceled" {
			if rawStatus == "" || rawStatus == curStatus {
				ignored = true
				outJob = public(row)
				return nil
			}
			return &QueueError{Msg: "job is already in terminal state " + curStatus, Status: 409}
		}

		now := clock.UTCNow()
		newStatus := curStatus
		switch rawStatus {
		case "":
			// Keep current status (heartbeat / detail update).
		case "progress":
			if curStatus == "queued" || curStatus == "starting" {
				newStatus = "running"
			}
		default:
			newStatus = rawStatus
		}

		prevExtState := row.Str("external_state")
		nextExtState := prevExtState
		if extState != "" {
			nextExtState = extState
		}
		nextDetail := row.Str("status_detail")
		if statusDetail != "" {
			nextDetail = statusDetail
		}
		nextLogPath := row.Str("log_path")
		if logPath != "" {
			nextLogPath = logPath
		}
		nextLog := row.Str("log")
		if tailAppend != "" {
			if nextLog != "" {
				nextLog = logTail(nextLog+"\n"+tailAppend, 200)
			} else {
				nextLog = logTail(tailAppend, 200)
			}
		}
		nextExtRef := row.Str("external_ref_json")
		if hasMetrics {
			var merr error
			nextExtRef, merr = mergeExternalMetrics(nextExtRef, body.Value("metrics"))
			if merr != nil {
				return merr
			}
		}
		gpuJSON := ""
		if len(gpuIDs) > 0 {
			gpuJSON = gpuIndicesJSON(gpuIDs)
		}

		var startedAt any
		if newStatus == "running" && strings.TrimSpace(row.Str("started_at")) == "" {
			startedAt = now
		}

		isTerminal := newStatus == "completed" || newStatus == "errored" || newStatus == "canceled"
		var endedAt any
		var codeVal any = row.Get("exit_code")
		nextErr := row.Str("error")
		if errText != "" {
			nextErr = errText
		}
		nextTokenHash := storedHash
		if isTerminal {
			endedAt = now
			becameDone = true
			nextTokenHash = "" // immediate revocation on terminal state
			if exitCode != nil {
				codeVal = *exitCode
			} else if newStatus == "completed" && codeVal == nil {
				codeVal = int64(0)
			} else if newStatus == "errored" && codeVal == nil {
				codeVal = int64(-1)
			}
			if newStatus == "errored" && nextErr == "" {
				nextErr = "external job reported errored"
			}
		} else if exitCode != nil {
			codeVal = *exitCode
		}

		rules := parseNotifyRules(row.Str("notify_on_json"))
		sent := parseNotifiedEvents(row.Str("notified_events_json"))
		var elapsedS int64
		if createdAt, ok := parseISO(row.Str("created_at")); ok {
			if d := int64(clock.Now().Sub(createdAt).Seconds()); d > 0 {
				elapsedS = d
			}
		}
		events = collectTransitionEvents(rules, sent, curStatus, newStatus, prevExtState, nextExtState, nextDetail, elapsedS)
		nextNotifiedEvents := encodeNotifiedEvents(sent)

		wake = decodeWake(row.Str("wake"))
		notifiedFlag := row.Int("notified")
		if isTerminal && !wake.IsZero() && hasNotifyRule(rules, "terminal") {
			notifiedFlag = 0
		}

		if _, err := tx.ExecContext(ctx, `UPDATE gpu_jobs SET
			status=?, external_state=?, status_detail=?, exit_code=?, error=?,
			log=?, log_path=?, external_ref_json=?,
			gpu_indices=CASE WHEN ? != '' THEN ? ELSE gpu_indices END,
			started_at=COALESCE(?, started_at), ended_at=COALESCE(?, ended_at),
			last_heartbeat_at=?, updated_at=?, callback_token_hash=?,
			notified_events_json=?, notified=?
			WHERE id=?`,
			newStatus, nextExtState, nextDetail, codeVal, nextErr,
			nextLog, nextLogPath, nextExtRef,
			gpuJSON, gpuJSON, startedAt, endedAt,
			now, now, nextTokenHash,
			nextNotifiedEvents, notifiedFlag, jobID); err != nil {
			return err
		}

		updated, found, err := sqlitedb.QueryOne(ctx, tx, "SELECT * FROM gpu_jobs WHERE id=? LIMIT 1", jobID)
		if err != nil {
			return err
		}
		if found {
			outJob = public(updated)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if ignored {
		return pyjson.NewObject("ok", true, "ignored", true, "reason", "already_terminal", "job", outJob), nil
	}
	if len(events) > 0 && outJob != nil {
		q.dispatchJobEvents(outJob, wake, events)
	}
	if becameDone {
		q.NotifyFinished()
	}
	return pyjson.NewObject("ok", true, "job", outJob), nil
}

// reapExternalWatch checks active external_watch jobs for queue_stall:<sec>
// thresholds and optional finite timeout_minutes expirations, independent of
// whether any local GPU servers exist in gpu_servers.yaml.
func (q *Queue) reapExternalWatch(_ *pyjson.Object) error {
	rows, err := q.query(`SELECT * FROM gpu_jobs WHERE execution_mode='external_watch' AND status IN ('queued','starting','running')`)
	if err != nil || len(rows) == 0 {
		return err
	}
	nowTime := clock.Now()
	now := clock.UTCNow()

	type pendingDispatch struct {
		job    *pyjson.Object
		wake   Wake
		events []JobEvent
	}
	var toDispatch []pendingDispatch
	var anyTimedOut bool

	for _, row := range rows {
		id := row.Str("id")
		status := row.Str("status")
		rules := parseNotifyRules(row.Str("notify_on_json"))
		sent := parseNotifiedEvents(row.Str("notified_events_json"))
		wake := decodeWake(row.Str("wake"))

		var elapsedS int64
		if createdAt, ok := parseISO(row.Str("created_at")); ok {
			if d := int64(nowTime.Sub(createdAt).Seconds()); d > 0 {
				elapsedS = d
			}
		}

		// 1. Finite timeout check (0 = unlimited).
		timeoutMin := row.Int("timeout_minutes")
		if timeoutMin > 0 {
			refStr := strings.TrimSpace(row.Str("started_at"))
			if refStr == "" {
				refStr = row.Str("created_at")
			}
			if refAt, ok := parseISO(refStr); ok && nowTime.Sub(refAt).Seconds() > float64(timeoutMin*60) {
				notifiedFlag := row.Int("notified")
				if !wake.IsZero() && hasNotifyRule(rules, "terminal") {
					notifiedFlag = 0
				}
				if err := q.exec(`UPDATE gpu_jobs SET status='errored', exit_code=-1,
					error='external watch timed out', callback_token_hash='',
					updated_at=?, ended_at=?, notified=?
					WHERE id=? AND status IN ('queued','starting','running')`,
					now, now, notifiedFlag, id); err != nil {
					return err
				}
				anyTimedOut = true
				continue
			}
		}

		// 2. Queue stall notifications while status == 'queued'.
		if status != "queued" || wake.IsZero() {
			continue
		}
		var triggered []JobEvent
		for _, r := range rules {
			if !strings.HasPrefix(r, "queue_stall:") || sent[r] {
				continue
			}
			sec, perr := strconv.ParseInt(strings.TrimPrefix(r, "queue_stall:"), 10, 64)
			if perr != nil || sec <= 0 || elapsedS < sec {
				continue
			}
			sent[r] = true
			triggered = append(triggered, JobEvent{
				Event:             "queue_stall",
				Rule:              r,
				PrevStatus:        status,
				Status:            status,
				PrevExternalState: row.Str("external_state"),
				ExternalState:     row.Str("external_state"),
				StatusDetail:      row.Str("status_detail"),
				ElapsedS:          elapsedS,
			})
		}
		if len(triggered) > 0 {
			if err := q.exec(`UPDATE gpu_jobs SET notified_events_json=?, updated_at=? WHERE id=? AND status='queued'`,
				encodeNotifiedEvents(sent), now, id); err != nil {
				return err
			}
			toDispatch = append(toDispatch, pendingDispatch{
				job:    public(row),
				wake:   wake,
				events: triggered,
			})
		}
	}

	for _, pd := range toDispatch {
		q.dispatchJobEvents(pd.job, pd.wake, pd.events)
	}
	if anyTimedOut {
		q.NotifyFinished()
	}
	return nil
}

// populateExternalWatchSpec validates and populates external_watch fields on spec.
func populateExternalWatchSpec(spec *jobSpec, body, pinnedServer *pyjson.Object) error {
	var err error
	if pinnedServer == nil {
		spec.backend = ExecutionModeExternalWatch
		spec.telemetryLevel = "external"
	}
	spec.externalID = strings.TrimSpace(strField(body, "external_id"))
	if spec.externalID != "" && !validExternalID(spec.externalID) {
		return qerr("external_id must be 1 to 128 printable characters")
	}
	if pinnedServer != nil && spec.externalID == "" {
		return qerr("external_id is required when watching a job via an external_script server")
	}
	spec.externalState = pytext.Prefix(strings.TrimSpace(strField(body, "external_state", "external_status")), 120)
	spec.statusDetail = pytext.Prefix(strings.TrimSpace(strField(body, "status_detail")), 500)
	if spec.externalRef, err = validateExternalRef(body.Value("external_ref")); err != nil {
		return err
	}
	if spec.initialStatus, err = validateInitialExternalStatus(body.Value("initial_status")); err != nil {
		return err
	}
	if spec.notifyOn, err = validateNotifyOn(body.Value("notify_on")); err != nil {
		return err
	}
	if rawCB, hasCB := body.Get("enable_callback"); hasCB && rawCB != nil {
		b, ok := rawCB.(bool)
		if !ok {
			return qerr("enable_callback must be a boolean")
		}
		spec.enableCallback = b
	} else {
		spec.enableCallback = pinnedServer == nil
	}
	defaultProv := "custom"
	if spec.enableCallback && pinnedServer == nil {
		defaultProv = "webhook"
	}
	if spec.provider, err = validateProvider(body.Value("provider"), ""); err != nil {
		return err
	}
	if spec.provider == "" {
		if spec.provider, err = validateProvider(body.Value("source"), defaultProv); err != nil {
			return err
		}
	}
	if pinnedServer != nil {
		if spec.pollIntervalS, err = queueInt(body.Value("poll_interval_s"), "poll_interval_s", 10, 3600, DefaultExternalPollIntervalS); err != nil {
			return err
		}
	} else if pyjson.Truthy(body.Value("poll_interval_s")) {
		if spec.pollIntervalS, err = queueInt(body.Value("poll_interval_s"), "poll_interval_s", 10, 3600, 0); err != nil {
			return err
		}
	}
	if spec.timeout, err = queueInt(body.Value("timeout_minutes"), "timeout_minutes", 0, MaxExternalTimeoutMinutes, 0); err != nil {
		return err
	}
	spec.gpuCount, spec.cpuCores, spec.minFreeRAM, spec.maxCPUPct, spec.minFree, spec.maxUtil = 0, 0, 0, 100, 0, 100
	if spec.enableCallback {
		spec.callbackToken, spec.callbackTokenHash = newCallbackToken()
	}
	return nil
}
