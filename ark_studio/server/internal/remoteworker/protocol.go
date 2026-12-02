// Package remoteworker implements ARK Studio's ToS-compliant Architecture 2
// remote workspace bridge (T-0247 / D-0104):
//
//   - Official agent CLIs (Claude / Codex / Gemini / Antigravity) keep running
//     unmodified on the ARK server with zero credential extraction or OAuth
//     proxying (no sub2api risk).
//   - A lightweight, zero-AI-CLI worker on the user's computer dials outbound
//     over the existing HTTPS/WSS port (/api/agent/v1/workers/ws).
//   - Bidirectional sub-second delta mirroring keeps the server's mirror_dir
//     and the user's local folder in sync so server agents operate natively at
//     0 ms disk I/O latency.
//   - Non-blocking async job streams let server agents trigger local builds,
//     tests, or hardware tools on the user's OS without blocking the agent turn.
package remoteworker

import "encoding/json"

// Wire message types over the multiplexed HTTPS/WSS connection.
const (
	MsgHello        = "hello"
	MsgWelcome      = "welcome"
	MsgPing         = "ping"
	MsgPong         = "pong"
	MsgSyncManifest = "sync.manifest"
	MsgSyncRequest  = "sync.request"
	MsgSyncPut      = "sync.put"
	MsgSyncDelete   = "sync.delete"
	MsgSyncAck      = "sync.ack"
	MsgExecStart    = "exec.start"
	MsgExecStarted  = "exec.started"
	MsgExecOutput   = "exec.output"
	MsgExecExit     = "exec.exit"
	MsgExecKill     = "exec.kill"
)

// MaxMessageBytes is the WebSocket frame cap for remote worker messages.
const MaxMessageBytes = 16 << 20 // 16 MiB (accommodates base64 of up to 8 MiB file)

// MaxFileBytes is the largest single file mirrored automatically.
const MaxFileBytes = 8 << 20 // 8 MiB

// Envelope is the top-level JSON frame on the worker WebSocket.
type Envelope struct {
	Type    string          `json:"type"`
	ID      string          `json:"id,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// HelloPayload is sent by the local worker right after WebSocket upgrade.
type HelloPayload struct {
	WorkerID  string `json:"worker_id"`
	Name      string `json:"name"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	RootName  string `json:"root_name"`
	AllowExec bool   `json:"allow_exec"`
	ReadOnly  bool   `json:"read_only"`
	Version   string `json:"version,omitempty"`
}

// WelcomePayload is returned by the ARK server upon accepting a worker.
type WelcomePayload struct {
	WorkerID  string `json:"worker_id"`
	MirrorDir string `json:"mirror_dir"`
	Owner     string `json:"owner"`
}

// FileMeta describes one mirrored file relative to the workspace root (POSIX slashes).
type FileMeta struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Mode    uint32 `json:"mode"`
	MtimeMS int64  `json:"mtime_ms"`
	SHA256  string `json:"sha256"`
}

// ManifestPayload carries a snapshot of tracked files for reconciliation.
type ManifestPayload struct {
	Authoritative bool       `json:"authoritative,omitempty"`
	Files         []FileMeta `json:"files"`
}

// SyncRequestPayload asks the peer to push specific relative paths.
type SyncRequestPayload struct {
	Paths []string `json:"paths"`
}

// SyncPutPayload transfers one file atomically across the mirror.
type SyncPutPayload struct {
	Path       string `json:"path"`
	Mode       uint32 `json:"mode"`
	MtimeMS    int64  `json:"mtime_ms"`
	SHA256     string `json:"sha256"`
	ContentB64 string `json:"content_b64"`
}

// SyncDeletePayload removes one relative file across the mirror.
type SyncDeletePayload struct {
	Path string `json:"path"`
}

// SyncAckPayload acknowledges a sync operation or reports an error.
type SyncAckPayload struct {
	Path   string `json:"path,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
	Error  string `json:"error,omitempty"`
}

// ExecStartPayload starts a non-blocking local command inside the worker's root.
type ExecStartPayload struct {
	JobID      string            `json:"job_id"`
	Cmd        string            `json:"cmd"`
	CwdRel     string            `json:"cwd_rel,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	TimeoutSec int               `json:"timeout_sec,omitempty"`
}

// ExecStartedPayload acknowledges that a local job process has spawned.
type ExecStartedPayload struct {
	JobID string `json:"job_id"`
	PID   int    `json:"pid"`
}

// ExecOutputPayload carries one streaming chunk of stdout or stderr.
type ExecOutputPayload struct {
	JobID  string `json:"job_id"`
	Stream string `json:"stream"` // "stdout" | "stderr"
	Data   string `json:"data"`
}

// ExecExitPayload reports completion of a local job.
type ExecExitPayload struct {
	JobID      string `json:"job_id"`
	ExitCode   int    `json:"exit_code"`
	DurationMS int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
	TimedOut   bool   `json:"timed_out,omitempty"`
	Killed     bool   `json:"killed,omitempty"`
}

// ExecKillPayload requests termination of a running local job.
type ExecKillPayload struct {
	JobID string `json:"job_id"`
}

func encodeEnvelope(typ, id string, payload any) ([]byte, error) {
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		raw = b
	}
	return json.Marshal(Envelope{Type: typ, ID: id, Payload: raw})
}
