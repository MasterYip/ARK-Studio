// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package remoteworker

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/wsock"
)

const (
	defaultSyncInterval = 2 * time.Second
	maxJobOutputBytes   = 2 << 20 // 2 MiB bounded output log per job
	maxJobsPerWorker    = 100
)

var safeIDRe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func sanitizeID(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	s = safeIDRe.ReplaceAllString(s, "_")
	s = strings.Trim(s, "._-")
	if len(s) > 64 {
		s = s[:64]
	}
	if s == "" {
		return fallback
	}
	return s
}

func randomID(prefix string) string {
	var b [8]byte
	rand.Read(b[:]) //nolint:errcheck
	return prefix + hex.EncodeToString(b[:])
}

// WorkerInfo is the public snapshot of a remote worker for REST/UI/agent APIs.
type WorkerInfo struct {
	ID                  string                  `json:"id"`
	Name                string                  `json:"name"`
	Owner               string                  `json:"owner"`
	OS                  string                  `json:"os"`
	Arch                string                  `json:"arch"`
	Hostname            string                  `json:"hostname,omitempty"`
	HomeDir             string                  `json:"home_dir,omitempty"`
	RootName            string                  `json:"root_name"`
	MirrorDir           string                  `json:"mirror_dir"`
	Mode                string                  `json:"mode,omitempty"`
	Scope               string                  `json:"scope,omitempty"`
	ProjectID           string                  `json:"project_id,omitempty"`
	AllowExec           bool                    `json:"allow_exec"`
	AllowUnrestrictedFS bool                    `json:"allow_unrestricted_fs"`
	ReadOnly            bool                    `json:"read_only"`
	LegacyIDs           []string                `json:"legacy_ids,omitempty"`
	Online              bool                    `json:"online"`
	ConnectedAt         string                  `json:"connected_at,omitempty"`
	LastSeenAt          string                  `json:"last_seen_at,omitempty"`
	LastSyncAt          string                  `json:"last_sync_at,omitempty"`
	TelemetryAt         string                  `json:"telemetry_at,omitempty"`
	SyncedFiles         int                     `json:"synced_files"`
	ActiveJobs          int                     `json:"active_jobs"`
	TotalJobs           int                     `json:"total_jobs"`
	ClientVersion       string                  `json:"client_version,omitempty"`
	CapabilitiesList    []string                `json:"capabilities_list,omitempty"`
	Capabilities        *ComputeCapabilities    `json:"capabilities,omitempty"`
	Telemetry           *TelemetryReportPayload `json:"telemetry,omitempty"`
}

// ComputeWorkerSnapshot captures a compute/hybrid worker's identity, capabilities, and latest telemetry.
type ComputeWorkerSnapshot struct {
	Info         WorkerInfo
	Capabilities *ComputeCapabilities
	Telemetry    *TelemetryReportPayload
	TelemetryAt  time.Time
}

// JobStatus represents the lifecycle state of an async local command job.
type JobStatus string

const (
	JobStatusRunning  JobStatus = "running"
	JobStatusDone     JobStatus = "done"
	JobStatusFailed   JobStatus = "failed"
	JobStatusKilled   JobStatus = "killed"
	JobStatusTimedOut JobStatus = "timed_out"
)

// JobSnapshot is returned by StartJob, ListJobs, and GetJob.
type JobSnapshot struct {
	ID         string    `json:"id"`
	WorkerID   string    `json:"worker_id"`
	Cmd        string    `json:"cmd"`
	CwdRel     string    `json:"cwd_rel,omitempty"`
	Status     JobStatus `json:"status"`
	PID        int       `json:"pid,omitempty"`
	ExitCode   *int      `json:"exit_code,omitempty"`
	Error      string    `json:"error,omitempty"`
	CreatedAt  string    `json:"created_at"`
	FinishedAt string    `json:"finished_at,omitempty"`
	DurationMS int64     `json:"duration_ms,omitempty"`
	Output     string    `json:"output,omitempty"`
	Offset     int       `json:"offset"`
	NextOffset int       `json:"next_offset"`
	TotalBytes int       `json:"total_bytes"`
	Truncated  bool      `json:"truncated,omitempty"`
}

// StartJobRequest describes a non-blocking local command submission.
type StartJobRequest struct {
	Cmd        string            `json:"cmd"`
	CwdRel     string            `json:"cwd_rel,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	TimeoutSec int               `json:"timeout_sec,omitempty"`
}

type jobRecord struct {
	id         string
	workerID   string
	cmd        string
	cwdRel     string
	status     JobStatus
	pid        int
	exitCode   *int
	errMsg     string
	createdAt  time.Time
	finishedAt time.Time
	durationMS int64

	buf        []byte
	baseOffset int // number of bytes discarded from front if ring buffer capped
	truncated  bool
}

func (j *jobRecord) appendOutput(data string) {
	if data == "" {
		return
	}
	j.buf = append(j.buf, data...)
	if len(j.buf) > maxJobOutputBytes {
		drop := len(j.buf) - maxJobOutputBytes
		j.buf = append([]byte(nil), j.buf[drop:]...)
		j.baseOffset += drop
		j.truncated = true
	}
}

func (j *jobRecord) snapshot(offset int, includeOutput bool) JobSnapshot {
	total := j.baseOffset + len(j.buf)
	snap := JobSnapshot{
		ID:         j.id,
		WorkerID:   j.workerID,
		Cmd:        j.cmd,
		CwdRel:     j.cwdRel,
		Status:     j.status,
		PID:        j.pid,
		ExitCode:   j.exitCode,
		Error:      j.errMsg,
		CreatedAt:  j.createdAt.UTC().Format(time.RFC3339),
		DurationMS: j.durationMS,
		Offset:     offset,
		NextOffset: total,
		TotalBytes: total,
		Truncated:  j.truncated,
	}
	if !j.finishedAt.IsZero() {
		snap.FinishedAt = j.finishedAt.UTC().Format(time.RFC3339)
	}
	if includeOutput {
		if offset < j.baseOffset {
			offset = j.baseOffset
			snap.Offset = offset
		}
		if offset < total {
			snap.Output = string(j.buf[offset-j.baseOffset:])
		}
	}
	return snap
}

type workerState struct {
	mu                  sync.Mutex
	id                  string
	name                string
	owner               string
	osName              string
	arch                string
	hostname            string
	homeDir             string
	rootName            string
	mirrorDir           string
	mode                string
	scope               string
	projectID           string
	allowExec           bool
	allowUnrestrictedFS bool
	readOnly            bool
	legacyIDs           []string
	clientVersion       string
	online              bool
	connectedAt         time.Time
	lastSeenAt          time.Time
	lastSyncAt          time.Time
	capabilities        *ComputeCapabilities
	telemetry           *TelemetryReportPayload
	telemetryAt         time.Time

	mirror     *MirrorEngine
	conn       *wsock.Conn
	sendCh     chan []byte
	stopCh     chan struct{}
	jobs       map[string]*jobRecord
	jobSeq     []string
	pendingRPC map[string]chan Envelope
	reconciled bool
}

func (w *workerState) infoLocked() WorkerInfo {
	active := 0
	for _, j := range w.jobs {
		if j.status == JobStatusRunning {
			active++
		}
	}
	if w.telemetry != nil {
		for _, mj := range w.telemetry.ActiveJobs {
			if mj.Status == "running" {
				active++
			}
		}
	}
	synced := 0
	if w.mirror != nil {
		synced = w.mirror.FileCount()
	}
	info := WorkerInfo{
		ID:                  w.id,
		Name:                w.name,
		Owner:               w.owner,
		OS:                  w.osName,
		Arch:                w.arch,
		Hostname:            w.hostname,
		HomeDir:             w.homeDir,
		RootName:            w.rootName,
		MirrorDir:           w.mirrorDir,
		Mode:                w.mode,
		Scope:               w.scope,
		ProjectID:           w.projectID,
		AllowExec:           w.allowExec,
		AllowUnrestrictedFS: w.allowUnrestrictedFS,
		ReadOnly:            w.readOnly,
		LegacyIDs:           append([]string(nil), w.legacyIDs...),
		Online:              w.online,
		SyncedFiles:         synced,
		ActiveJobs:          active,
		TotalJobs:           len(w.jobs),
		ClientVersion:       w.clientVersion,
		CapabilitiesList:    w.capabilitiesListLocked(),
		Capabilities:        cloneCapabilities(w.capabilities),
		Telemetry:           cloneTelemetry(w.telemetry),
	}
	if !w.connectedAt.IsZero() {
		info.ConnectedAt = w.connectedAt.UTC().Format(time.RFC3339)
	}
	if !w.lastSeenAt.IsZero() {
		info.LastSeenAt = w.lastSeenAt.UTC().Format(time.RFC3339)
	} else if !w.connectedAt.IsZero() {
		info.LastSeenAt = w.connectedAt.UTC().Format(time.RFC3339)
	}
	if !w.lastSyncAt.IsZero() {
		info.LastSyncAt = w.lastSyncAt.UTC().Format(time.RFC3339)
	}
	if !w.telemetryAt.IsZero() {
		info.TelemetryAt = w.telemetryAt.UTC().Format(time.RFC3339)
	}
	return info
}

func (w *workerState) enqueue(typ, id string, payload any) error {
	raw, err := encodeEnvelope(typ, id, payload)
	if err != nil {
		return err
	}
	w.mu.Lock()
	ch := w.sendCh
	online := w.online
	w.mu.Unlock()
	if !online || ch == nil {
		return errors.New("worker is offline")
	}
	select {
	case ch <- raw:
		return nil
	default:
		return errors.New("worker outbound queue full")
	}
}

// Hub manages all remote workers connected to an ARK Server instance.
type Hub struct {
	mirrorRoot   string
	syncInterval time.Duration
	PingInterval time.Duration // WebSocket keepalive ping interval (default 20s)
	ReadTimeout  time.Duration // WebSocket read watchdog timeout (default 65s)
	OnTelemetry  func(workerID, owner string, report TelemetryReportPayload)

	mu             sync.RWMutex
	workers        map[string]*workerState // keyed by workerID
	legacyRedirect map[string]string       // legacyID -> primaryID
}

// NewHub creates a Hub storing server-side workspace mirrors under mirrorRoot.
func NewHub(mirrorRoot string) *Hub {
	h := &Hub{
		mirrorRoot:     mirrorRoot,
		syncInterval:   defaultSyncInterval,
		workers:        map[string]*workerState{},
		legacyRedirect: map[string]string{},
	}
	h.loadRegistry()
	return h
}

// SetSyncInterval overrides the server-side mirror watch interval (for tests).
func (h *Hub) SetSyncInterval(d time.Duration) {
	if d > 0 {
		h.syncInterval = d
	}
}

// ServeConn takes ownership of an authenticated worker WebSocket connection,
// performs the hello/welcome handshake, runs non-blocking mirror & job loops,
// and cleans up on disconnect.
func (h *Hub) ServeConn(ctx context.Context, conn *wsock.Conn, owner string) error {
	conn.MaxSize = MaxMessageBytes
	h.configureConnWatchdog(conn)
	defer conn.Close(wsock.CloseNormal, "") //nolint:errcheck

	// First frame must be MsgHello.
	op, raw, err := conn.ReadMessage()
	if err != nil {
		return err
	}
	if op != wsock.OpText {
		return errors.New("expected text hello frame")
	}
	var env Envelope
	if err := json.Unmarshal(raw, &env); err != nil || env.Type != MsgHello {
		return errors.New("first message must be hello")
	}
	var hello HelloPayload
	if err := json.Unmarshal(env.Payload, &hello); err != nil {
		return fmt.Errorf("invalid hello payload: %w", err)
	}

	safeOwner := sanitizeID(owner, "local")
	workerID := sanitizeID(hello.WorkerID, "")
	if workerID == "" {
		workerID = randomID("wk_")
	}
	mode, err := normalizeMode(hello.Mode)
	if err != nil {
		return err
	}
	hello.Mode = mode
	scope, err := normalizeScope(hello.Scope)
	if err != nil {
		return err
	}
	hello.Scope = scope

	mirrorDir := ""
	if mode != ModeCompute && mode != ModeDevice {
		mirrorDir = filepath.Join(h.mirrorRoot, safeOwner, workerID)
		if err := os.MkdirAll(mirrorDir, 0o755); err != nil {
			return fmt.Errorf("create mirror dir: %w", err)
		}
	}

	w, prevStop, err := h.attachWorker(workerID, safeOwner, mirrorDir, hello, conn)
	if err != nil {
		return err
	}
	h.saveRegistry()
	if prevStop != nil {
		select {
		case <-prevStop:
		default:
			close(prevStop)
		}
	}

	w.mu.Lock()
	sendCh := w.sendCh
	stopCh := w.stopCh
	w.mu.Unlock()

	// Send welcome immediately; always detach worker on encode or write error.
	if err := h.sendWelcome(w, conn, env.ID, workerID, mirrorDir, safeOwner); err != nil {
		return err
	}

	// Non-blocking outbound writer + periodic keepalive ping.
	writeDone := make(chan struct{})
	go func() {
		defer close(writeDone)
		pingTick := time.NewTicker(h.pingInterval())
		defer pingTick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-stopCh:
				return
			case msg := <-sendCh:
				if err := conn.WriteMessage(wsock.OpText, msg); err != nil {
					conn.Close(wsock.CloseGoingAway, "write failed") //nolint:errcheck
					return
				}
			case <-pingTick.C:
				if err := conn.Ping(); err != nil {
					conn.Close(wsock.CloseGoingAway, "ping failed") //nolint:errcheck
					return
				}
			}
		}
	}()

	// Server-side mirror watcher stays active so device<->hybrid hot-updates sync without reconnect.
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		h.runMirrorWatchLoop(ctx, w, stopCh)
	}()

	// Read loop (inbound sync deltas and async job streams).
	go func() {
		select {
		case <-ctx.Done():
			conn.Close(wsock.CloseGoingAway, "server shutdown") //nolint:errcheck
		case <-stopCh:
			conn.Close(wsock.CloseGoingAway, "replaced") //nolint:errcheck
		}
	}()

	var readErr error
	for {
		op, msg, err := conn.ReadMessage()
		if err != nil {
			readErr = err
			break
		}
		if op != wsock.OpText {
			continue
		}
		var in Envelope
		if err := json.Unmarshal(msg, &in); err != nil {
			continue
		}
		h.handleInbound(w, in)
	}

	h.detachWorker(w, conn)
	<-writeDone
	<-watchDone
	return readErr
}

func (h *Hub) attachWorker(id, owner, mirrorDir string, hello HelloPayload, conn *wsock.Conn) (*workerState, chan struct{}, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.canAttachLegacyIDLocked(id, owner) {
		return nil, nil, fmt.Errorf("worker id %q belongs to another user", id)
	}
	delete(h.legacyRedirect, id)
	if existing, ok := h.workers[id]; ok {
		existing.mu.Lock()
		if existing.owner != owner {
			existing.mu.Unlock()
			return nil, nil, fmt.Errorf("worker id %q belongs to another user", id)
		}
		prevStop := existing.stopCh
		if existing.conn != nil {
			existing.conn.Close(wsock.CloseGoingAway, "reconnected") //nolint:errcheck
		}
		for reqID, ch := range existing.pendingRPC {
			close(ch)
			delete(existing.pendingRPC, reqID)
		}
		existing.name = firstNonEmpty(hello.Name, existing.name, id)
		existing.osName = hello.OS
		existing.arch = hello.Arch
		existing.hostname = firstNonEmpty(hello.Hostname, existing.hostname)
		existing.homeDir = firstNonEmpty(hello.HomeDir, existing.homeDir)
		existing.rootName = hello.RootName
		existing.mirrorDir = mirrorDir
		existing.mode = hello.Mode
		existing.scope = hello.Scope
		existing.projectID = hello.ProjectID
		existing.capabilities = cloneCapabilities(hello.Capabilities)
		existing.allowExec = hello.AllowExec
		existing.allowUnrestrictedFS = hello.AllowUnrestrictedFS
		existing.readOnly = hello.ReadOnly
		existing.clientVersion = hello.Version
		if mirrorDir != "" {
			if existing.mirror == nil || existing.mirror.Root != mirrorDir {
				existing.mirror = NewMirrorEngine(mirrorDir)
			}
			if h.syncInterval >= 500*time.Millisecond {
				existing.mirror.MinScanInterval = h.syncInterval
			}
		} else {
			existing.mirror = nil
		}
		existing.conn = conn
		existing.sendCh = make(chan []byte, 256)
		existing.stopCh = make(chan struct{})
		existing.pendingRPC = map[string]chan Envelope{}
		existing.online = true
		existing.connectedAt = time.Now()
		existing.lastSeenAt = existing.connectedAt
		existing.reconciled = false
		existing.mu.Unlock()
		if accepted := h.registerLegacyIDsLocked(id, owner, hello.LegacyIDs); len(accepted) > 0 {
			existing.mu.Lock()
			existing.legacyIDs = dedupStrings(append(append([]string(nil), existing.legacyIDs...), accepted...))
			existing.mu.Unlock()
		}
		return existing, prevStop, nil
	}

	var mirror *MirrorEngine
	if mirrorDir != "" {
		mirror = NewMirrorEngine(mirrorDir)
		if h.syncInterval >= 500*time.Millisecond {
			mirror.MinScanInterval = h.syncInterval
		}
	}
	now := time.Now()
	w := &workerState{
		id:                  id,
		name:                firstNonEmpty(hello.Name, hello.Hostname, hello.RootName, id),
		owner:               owner,
		osName:              hello.OS,
		arch:                hello.Arch,
		hostname:            hello.Hostname,
		homeDir:             hello.HomeDir,
		rootName:            hello.RootName,
		mirrorDir:           mirrorDir,
		mode:                hello.Mode,
		scope:               hello.Scope,
		projectID:           hello.ProjectID,
		capabilities:        cloneCapabilities(hello.Capabilities),
		allowExec:           hello.AllowExec,
		allowUnrestrictedFS: hello.AllowUnrestrictedFS,
		readOnly:            hello.ReadOnly,
		clientVersion:       hello.Version,
		online:              true,
		connectedAt:         now,
		lastSeenAt:          now,
		mirror:              mirror,
		conn:                conn,
		sendCh:              make(chan []byte, 256),
		stopCh:              make(chan struct{}),
		jobs:                map[string]*jobRecord{},
		pendingRPC:          map[string]chan Envelope{},
	}
	h.workers[id] = w
	if accepted := h.registerLegacyIDsLocked(id, owner, hello.LegacyIDs); len(accepted) > 0 {
		w.legacyIDs = accepted
	}
	return w, nil, nil
}

func (h *Hub) detachWorker(w *workerState, conn *wsock.Conn) {
	w.mu.Lock()
	if w.conn != conn {
		w.mu.Unlock()
		return // already replaced by a newer reconnect
	}
	w.online = false
	w.conn = nil
	w.lastSeenAt = time.Now()
	if w.stopCh != nil {
		select {
		case <-w.stopCh:
		default:
			close(w.stopCh)
		}
		w.stopCh = nil
	}
	for reqID, ch := range w.pendingRPC {
		close(ch)
		delete(w.pendingRPC, reqID)
	}
	now := time.Now()
	for _, j := range w.jobs {
		if j.status == JobStatusRunning {
			j.status = JobStatusFailed
			j.errMsg = "worker disconnected"
			j.finishedAt = now
			j.durationMS = now.Sub(j.createdAt).Milliseconds()
		}
	}
	w.mu.Unlock()
}

func (h *Hub) handleInbound(w *workerState, in Envelope) {
	switch in.Type {
	case MsgPing:
		_ = w.enqueue(MsgPong, in.ID, nil)
	case MsgSyncManifest:
		if w.mirror == nil {
			return
		}
		var m ManifestPayload
		if err := json.Unmarshal(in.Payload, &m); err != nil {
			return
		}
		h.reconcileFromClientManifest(w, m)
	case MsgSyncPut:
		if w.mirror == nil {
			return
		}
		var p SyncPutPayload
		if err := json.Unmarshal(in.Payload, &p); err != nil {
			return
		}
		if err := w.mirror.ApplyPut(p); err != nil {
			_ = w.enqueue(MsgSyncAck, in.ID, SyncAckPayload{Path: p.Path, Error: err.Error()})
			return
		}
		w.mu.Lock()
		w.lastSyncAt = time.Now()
		w.mu.Unlock()
		_ = w.enqueue(MsgSyncAck, in.ID, SyncAckPayload{Path: p.Path, SHA256: p.SHA256})
	case MsgSyncDelete:
		if w.mirror == nil {
			return
		}
		var d SyncDeletePayload
		if err := json.Unmarshal(in.Payload, &d); err != nil {
			return
		}
		if err := w.mirror.ApplyDelete(d.Path); err != nil {
			_ = w.enqueue(MsgSyncAck, in.ID, SyncAckPayload{Path: d.Path, Error: err.Error()})
			return
		}
		w.mu.Lock()
		w.lastSyncAt = time.Now()
		w.mu.Unlock()
		_ = w.enqueue(MsgSyncAck, in.ID, SyncAckPayload{Path: d.Path})
	case MsgExecStarted:
		var p ExecStartedPayload
		if err := json.Unmarshal(in.Payload, &p); err != nil {
			return
		}
		w.mu.Lock()
		if j, ok := w.jobs[p.JobID]; ok {
			j.pid = p.PID
		}
		w.mu.Unlock()
	case MsgExecOutput:
		var p ExecOutputPayload
		if err := json.Unmarshal(in.Payload, &p); err != nil {
			return
		}
		w.mu.Lock()
		if j, ok := w.jobs[p.JobID]; ok {
			j.appendOutput(p.Data)
		}
		w.mu.Unlock()
	case MsgExecExit:
		var p ExecExitPayload
		if err := json.Unmarshal(in.Payload, &p); err != nil {
			return
		}
		w.mu.Lock()
		if j, ok := w.jobs[p.JobID]; ok {
			code := p.ExitCode
			j.exitCode = &code
			j.errMsg = p.Error
			j.finishedAt = time.Now()
			j.durationMS = p.DurationMS
			switch {
			case p.Killed:
				j.status = JobStatusKilled
			case p.TimedOut:
				j.status = JobStatusTimedOut
			case p.Error != "" || p.ExitCode != 0:
				j.status = JobStatusFailed
			default:
				j.status = JobStatusDone
			}
		}
		w.mu.Unlock()
	case MsgTelemetryReport:
		var rep TelemetryReportPayload
		if err := json.Unmarshal(in.Payload, &rep); err != nil {
			return
		}
		w.mu.Lock()
		w.telemetry = cloneTelemetry(&rep)
		w.telemetryAt = time.Now()
		workerID := w.id
		owner := w.owner
		w.mu.Unlock()
		h.deliverRPC(w, in)
		if cb := h.OnTelemetry; cb != nil {
			cb(workerID, owner, rep)
		}
	case MsgWorkerUpdate:
		h.handleWorkerUpdate(w, in)
	case MsgJobLaunched, MsgJobStatus, MsgJobCanceled, MsgJobLogsResp, MsgEnvResult,
		MsgExecRunResp, MsgFSStatResp, MsgFSListResp, MsgFSReadResp, MsgFSWriteResp:
		h.deliverRPC(w, in)
	}
}

func (h *Hub) deliverRPC(w *workerState, in Envelope) {
	if in.ID == "" {
		return
	}
	w.mu.Lock()
	ch, ok := w.pendingRPC[in.ID]
	if ok {
		delete(w.pendingRPC, in.ID)
	}
	w.mu.Unlock()
	if ok {
		select {
		case ch <- in:
		default:
		}
	}
}

func (h *Hub) callRPC(ctx context.Context, w *workerState, reqType string, payload any) (Envelope, error) {
	reqID := randomID("rpc_")
	ch := make(chan Envelope, 1)
	w.mu.Lock()
	if !w.online {
		w.mu.Unlock()
		return Envelope{}, errors.New("worker is offline")
	}
	if w.pendingRPC == nil {
		w.pendingRPC = map[string]chan Envelope{}
	}
	w.pendingRPC[reqID] = ch
	w.mu.Unlock()

	defer func() {
		w.mu.Lock()
		delete(w.pendingRPC, reqID)
		w.mu.Unlock()
	}()

	if err := w.enqueue(reqType, reqID, payload); err != nil {
		return Envelope{}, err
	}
	select {
	case resp, ok := <-ch:
		if !ok {
			return Envelope{}, errors.New("worker disconnected")
		}
		return resp, nil
	case <-ctx.Done():
		return Envelope{}, ctx.Err()
	}
}

func (h *Hub) reconcileFromClientManifest(w *workerState, clientManifest ManifestPayload) {
	serverFiles, _, err := w.mirror.ScanForce()
	if err != nil {
		return
	}
	clientByPath := make(map[string]FileMeta, len(clientManifest.Files))
	var needFromClient []string
	for _, cf := range clientManifest.Files {
		cleanRel, _, err := SafeRelPath(w.mirrorDir, cf.Path)
		if err != nil {
			continue
		}
		cf.Path = cleanRel
		clientByPath[cleanRel] = cf
		sf, ok := serverFiles[cleanRel]
		if !ok || sf.SHA256 != cf.SHA256 {
			needFromClient = append(needFromClient, cleanRel)
		}
	}
	// Client local folder is authoritative on connect: prune stale files on server mirror.
	if clientManifest.Authoritative {
		for rel := range serverFiles {
			if _, ok := clientByPath[rel]; !ok {
				_ = w.mirror.ApplyDelete(rel)
				delete(serverFiles, rel)
			}
		}
	}
	w.mirror.Seed(serverFiles)
	w.mu.Lock()
	w.reconciled = true
	w.lastSyncAt = time.Now()
	w.mu.Unlock()
	if len(needFromClient) > 0 {
		sort.Strings(needFromClient)
		_ = w.enqueue(MsgSyncRequest, "", SyncRequestPayload{Paths: needFromClient})
	}
}

// ListWorkers returns all workers belonging to owner (or all if owner == "").
func (h *Hub) ListWorkers(owner string) []WorkerInfo {
	safeOwner := ""
	if owner != "" {
		safeOwner = sanitizeID(owner, "local")
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]WorkerInfo, 0, len(h.workers))
	for _, w := range h.workers {
		w.mu.Lock()
		if safeOwner == "" || w.owner == safeOwner {
			out = append(out, w.infoLocked())
		}
		w.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// GetWorker returns one worker owned by owner.
func (h *Hub) GetWorker(owner, workerID string) (WorkerInfo, bool) {
	w, ok := h.lookupOwned(owner, workerID)
	if !ok {
		return WorkerInfo{}, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.infoLocked(), true
}

func (h *Hub) lookupOwned(owner, workerID string) (*workerState, bool) {
	safeOwner := sanitizeID(owner, "local")
	h.mu.RLock()
	workerID = h.resolveWorkerIDLocked(workerID)
	w, ok := h.workers[workerID]
	h.mu.RUnlock()
	if !ok {
		return nil, false
	}
	w.mu.Lock()
	match := owner == "" || w.owner == safeOwner
	w.mu.Unlock()
	if !match {
		return nil, false
	}
	return w, true
}

// TriggerSync pushes any pending server-side edits immediately to the worker.
func (h *Hub) TriggerSync(owner, workerID string) (int, int, error) {
	w, ok := h.lookupOwned(owner, workerID)
	if !ok {
		return 0, 0, errors.New("worker not found")
	}
	w.mu.Lock()
	online := w.online
	ro := w.readOnly
	mirror := w.mirror
	w.mu.Unlock()
	if !online {
		return 0, 0, errors.New("worker is offline")
	}
	if ro || mirror == nil {
		return 0, 0, nil
	}
	changed, deleted, err := mirror.DiffForce()
	if err != nil {
		return 0, 0, err
	}
	puts, dels := 0, 0
	for _, meta := range changed {
		put, err := mirror.ReadForPut(meta.Path)
		if err != nil {
			continue
		}
		if w.enqueue(MsgSyncPut, "", put) == nil {
			puts++
		}
	}
	for _, rel := range deleted {
		if w.enqueue(MsgSyncDelete, "", SyncDeletePayload{Path: rel}) == nil {
			dels++
		}
	}
	if puts > 0 || dels > 0 {
		w.mu.Lock()
		w.lastSyncAt = time.Now()
		w.mu.Unlock()
	}
	return puts, dels, nil
}

// StartJob submits a non-blocking command to run on the user's computer and
// immediately returns the running JobSnapshot (never waiting for completion).
func (h *Hub) StartJob(owner, workerID string, req StartJobRequest) (JobSnapshot, error) {
	if strings.TrimSpace(req.Cmd) == "" {
		return JobSnapshot{}, errors.New("cmd is required")
	}
	w, ok := h.lookupOwned(owner, workerID)
	if !ok {
		return JobSnapshot{}, errors.New("worker not found")
	}
	w.mu.Lock()
	online := w.online
	allowExec := w.allowExec
	w.mu.Unlock()
	if !online {
		return JobSnapshot{}, errors.New("worker is offline")
	}
	if !allowExec {
		return JobSnapshot{}, errors.New("remote command execution is disabled on this worker (--no-exec)")
	}
	if req.CwdRel != "" && req.CwdRel != "." {
		if _, _, err := SafeRelPath(w.mirrorDir, req.CwdRel); err != nil {
			return JobSnapshot{}, fmt.Errorf("invalid cwd_rel: %w", err)
		}
	}

	jobID := randomID("wj_")
	rec := &jobRecord{
		id:        jobID,
		workerID:  workerID,
		cmd:       req.Cmd,
		cwdRel:    req.CwdRel,
		status:    JobStatusRunning,
		createdAt: time.Now(),
	}

	w.mu.Lock()
	w.jobs[jobID] = rec
	w.jobSeq = append(w.jobSeq, jobID)
	// Prune oldest completed jobs if over cap.
	for len(w.jobSeq) > maxJobsPerWorker {
		oldest := w.jobSeq[0]
		if oj, exists := w.jobs[oldest]; exists && oj.status != JobStatusRunning {
			delete(w.jobs, oldest)
			w.jobSeq = w.jobSeq[1:]
		} else {
			break
		}
	}
	snap := rec.snapshot(0, false)
	w.mu.Unlock()

	if err := w.enqueue(MsgExecStart, jobID, ExecStartPayload{
		JobID:      jobID,
		Cmd:        req.Cmd,
		CwdRel:     req.CwdRel,
		Env:        req.Env,
		TimeoutSec: req.TimeoutSec,
	}); err != nil {
		w.mu.Lock()
		rec.status = JobStatusFailed
		rec.errMsg = err.Error()
		rec.finishedAt = time.Now()
		w.mu.Unlock()
		return JobSnapshot{}, err
	}
	return snap, nil
}

// ListJobs returns recent jobs for one worker (newest first, without full output).
func (h *Hub) ListJobs(owner, workerID string) ([]JobSnapshot, error) {
	w, ok := h.lookupOwned(owner, workerID)
	if !ok {
		return nil, errors.New("worker not found")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]JobSnapshot, 0, len(w.jobSeq))
	for i := len(w.jobSeq) - 1; i >= 0; i-- {
		if j, exists := w.jobs[w.jobSeq[i]]; exists {
			out = append(out, j.snapshot(0, false))
		}
	}
	return out, nil
}

// GetJob returns one job's status and incremental output starting at offset.
func (h *Hub) GetJob(owner, workerID, jobID string, offset int) (JobSnapshot, error) {
	w, ok := h.lookupOwned(owner, workerID)
	if !ok {
		return JobSnapshot{}, errors.New("worker not found")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	j, exists := w.jobs[jobID]
	if !exists {
		return JobSnapshot{}, errors.New("job not found")
	}
	if offset < 0 {
		offset = 0
	}
	return j.snapshot(offset, true), nil
}

// KillJob sends an asynchronous termination request for a running local job.
func (h *Hub) KillJob(owner, workerID, jobID string) error {
	w, ok := h.lookupOwned(owner, workerID)
	if !ok {
		return errors.New("worker not found")
	}
	w.mu.Lock()
	_, exists := w.jobs[jobID]
	w.mu.Unlock()
	if !exists {
		return errors.New("job not found")
	}
	return w.enqueue(MsgExecKill, jobID, ExecKillPayload{JobID: jobID})
}

func (h *Hub) lookupByID(workerID string) (*workerState, bool) {
	h.mu.RLock()
	workerID = h.resolveWorkerIDLocked(workerID)
	w, ok := h.workers[workerID]
	h.mu.RUnlock()
	return w, ok
}

// ListComputeWorkers returns all workers running in compute or hybrid mode.
func (h *Hub) ListComputeWorkers() []ComputeWorkerSnapshot {
	h.mu.RLock()
	defer h.mu.RUnlock()
	var out []ComputeWorkerSnapshot
	for _, w := range h.workers {
		w.mu.Lock()
		if isSupervisedMode(w.mode) {
			out = append(out, ComputeWorkerSnapshot{
				Info:         w.infoLocked(),
				Capabilities: cloneCapabilities(w.capabilities),
				Telemetry:    cloneTelemetry(w.telemetry),
				TelemetryAt:  w.telemetryAt,
			})
		}
		w.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Info.ID < out[j].Info.ID
	})
	return out
}

// GetComputeWorker returns the snapshot of one compute/hybrid worker by ID.
func (h *Hub) GetComputeWorker(workerID string) (ComputeWorkerSnapshot, bool) {
	w, ok := h.lookupByID(workerID)
	if !ok {
		return ComputeWorkerSnapshot{}, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !isSupervisedMode(w.mode) {
		return ComputeWorkerSnapshot{}, false
	}
	return ComputeWorkerSnapshot{
		Info:         w.infoLocked(),
		Capabilities: cloneCapabilities(w.capabilities),
		Telemetry:    cloneTelemetry(w.telemetry),
		TelemetryAt:  w.telemetryAt,
	}, true
}

// ProbeComputeWorker triggers an immediate telemetry probe on a compute worker.
func (h *Hub) ProbeComputeWorker(ctx context.Context, workerID string) (TelemetryReportPayload, error) {
	w, ok := h.lookupByID(workerID)
	if !ok {
		return TelemetryReportPayload{}, errors.New("worker not found")
	}
	resp, err := h.callRPC(ctx, w, MsgTelemetryProbe, nil)
	if err != nil {
		return TelemetryReportPayload{}, err
	}
	var rep TelemetryReportPayload
	if err := json.Unmarshal(resp.Payload, &rep); err != nil {
		return TelemetryReportPayload{}, err
	}
	if rep.Error != "" {
		return rep, errors.New(rep.Error)
	}
	return rep, nil
}

// LaunchManagedJob launches a detached process-group job on a compute worker.
func (h *Hub) LaunchManagedJob(ctx context.Context, workerID string, req JobLaunchPayload) (JobLaunchedPayload, error) {
	w, ok := h.lookupByID(workerID)
	if !ok {
		return JobLaunchedPayload{}, errors.New("worker not found")
	}
	resp, err := h.callRPC(ctx, w, MsgJobLaunch, req)
	if err != nil {
		return JobLaunchedPayload{}, err
	}
	var out JobLaunchedPayload
	if err := json.Unmarshal(resp.Payload, &out); err != nil {
		return JobLaunchedPayload{}, err
	}
	if out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}

// PollManagedJob queries the live status of a detached job on a compute worker.
func (h *Hub) PollManagedJob(ctx context.Context, workerID, jobID string) (ManagedJobState, error) {
	w, ok := h.lookupByID(workerID)
	if !ok {
		return ManagedJobState{}, errors.New("worker not found")
	}
	resp, err := h.callRPC(ctx, w, MsgJobPoll, JobPollPayload{JobID: jobID})
	if err != nil {
		return ManagedJobState{}, err
	}
	var out ManagedJobState
	if err := json.Unmarshal(resp.Payload, &out); err != nil {
		return ManagedJobState{}, err
	}
	return out, nil
}

// CancelManagedJob terminates a detached job's process group on a compute worker.
func (h *Hub) CancelManagedJob(ctx context.Context, workerID, jobID string, graceSec int) (JobCanceledPayload, error) {
	w, ok := h.lookupByID(workerID)
	if !ok {
		return JobCanceledPayload{}, errors.New("worker not found")
	}
	resp, err := h.callRPC(ctx, w, MsgJobCancel, JobCancelPayload{JobID: jobID, GraceSec: graceSec})
	if err != nil {
		return JobCanceledPayload{}, err
	}
	var out JobCanceledPayload
	if err := json.Unmarshal(resp.Payload, &out); err != nil {
		return JobCanceledPayload{}, err
	}
	if !out.OK && out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}

// ManagedJobLogs fetches the tail of a detached job's stdout/stderr log.
func (h *Hub) ManagedJobLogs(ctx context.Context, workerID, jobID string, tail int) (JobLogsRespPayload, error) {
	w, ok := h.lookupByID(workerID)
	if !ok {
		return JobLogsRespPayload{}, errors.New("worker not found")
	}
	resp, err := h.callRPC(ctx, w, MsgJobLogs, JobLogsPayload{JobID: jobID, Tail: tail})
	if err != nil {
		return JobLogsRespPayload{}, err
	}
	var out JobLogsRespPayload
	if err := json.Unmarshal(resp.Payload, &out); err != nil {
		return JobLogsRespPayload{}, err
	}
	if out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}

// EnsureWorkerEnv verifies or provisions a named runtime environment on a compute worker.
func (h *Hub) EnsureWorkerEnv(ctx context.Context, workerID string, req EnvEnsurePayload) (EnvResultPayload, error) {
	w, ok := h.lookupByID(workerID)
	if !ok {
		return EnvResultPayload{}, errors.New("worker not found")
	}
	resp, err := h.callRPC(ctx, w, MsgEnvEnsure, req)
	if err != nil {
		return EnvResultPayload{}, err
	}
	var out EnvResultPayload
	if err := json.Unmarshal(resp.Payload, &out); err != nil {
		return EnvResultPayload{}, err
	}
	if !out.Ready && out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}

// ForceDisconnect closes the active WebSocket connection for workerID (used in resilience tests).
func (h *Hub) ForceDisconnect(workerID string) bool {
	w, ok := h.lookupByID(workerID)
	if !ok {
		return false
	}
	w.mu.Lock()
	conn := w.conn
	w.mu.Unlock()
	if conn == nil {
		return false
	}
	_ = conn.Close(wsock.CloseGoingAway, "forced disconnect")
	return true
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
