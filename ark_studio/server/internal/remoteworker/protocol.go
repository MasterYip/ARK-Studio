// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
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

// Worker operating modes and resource sharing scopes (F-0055 / D-0202, T-0929).
const (
	ModeDevice    = "device" // general SSH-equivalent external device tunnel (zero mirror by default)
	ModeWorkspace = "workspace"
	ModeCompute   = "compute"
	ModeHybrid    = "hybrid"

	ScopePersonal = "personal"
	ScopeProject  = "project"
	ScopeOrg      = "org"
)

// Wire message types over the multiplexed HTTPS/WSS connection.
const (
	MsgHello           = "hello"
	MsgWelcome         = "welcome"
	MsgPing            = "ping"
	MsgPong            = "pong"
	MsgSyncManifest    = "sync.manifest"
	MsgSyncRequest     = "sync.request"
	MsgSyncPut         = "sync.put"
	MsgSyncDelete      = "sync.delete"
	MsgSyncAck         = "sync.ack"
	MsgExecStart       = "exec.start"
	MsgExecStarted     = "exec.started"
	MsgExecOutput      = "exec.output"
	MsgExecExit        = "exec.exit"
	MsgExecKill        = "exec.kill"
	MsgTelemetryReport = "telemetry.report"
	MsgTelemetryProbe  = "telemetry.probe"
	MsgJobLaunch       = "job.launch"
	MsgJobLaunched     = "job.launched"
	MsgJobPoll         = "job.poll"
	MsgJobStatus       = "job.status"
	MsgJobCancel       = "job.cancel"
	MsgJobCanceled     = "job.canceled"
	MsgJobLogs         = "job.logs"
	MsgJobLogsResp     = "job.logs.resp"
	MsgEnvProbe        = "env.probe"
	MsgEnvEnsure       = "env.ensure"
	MsgEnvResult       = "env.result"
	MsgExecRun         = "exec.run"
	MsgExecRunResp     = "exec.run.resp"
	MsgFSStat          = "fs.stat"
	MsgFSStatResp      = "fs.stat.resp"
	MsgFSList          = "fs.list"
	MsgFSListResp      = "fs.list.resp"
	MsgFSRead          = "fs.read"
	MsgFSReadResp      = "fs.read.resp"
	MsgFSWrite         = "fs.write"
	MsgFSWriteResp     = "fs.write.resp"
	MsgWorkerUpdate    = "worker.update"
	MsgWorkerUpdated   = "worker.updated"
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
	WorkerID            string               `json:"worker_id"`
	Name                string               `json:"name"`
	OS                  string               `json:"os"`
	Arch                string               `json:"arch"`
	RootName            string               `json:"root_name"`
	AllowExec           bool                 `json:"allow_exec"`
	AllowUnrestrictedFS bool                 `json:"allow_unrestricted_fs,omitempty"`
	ReadOnly            bool                 `json:"read_only"`
	LegacyIDs           []string             `json:"legacy_ids,omitempty"`
	Version             string               `json:"version,omitempty"`
	Mode                string               `json:"mode,omitempty"`
	Scope               string               `json:"scope,omitempty"`
	ProjectID           string               `json:"project_id,omitempty"`
	Hostname            string               `json:"hostname,omitempty"`
	HomeDir             string               `json:"home_dir,omitempty"`
	Capabilities        *ComputeCapabilities `json:"capabilities,omitempty"`
}

// WorkerUpdatePayload hot-updates the connected worker's own configuration over
// the existing WebSocket without disconnecting. The server never reads any
// target worker_id from this payload and only mutates the sender connection.
type WorkerUpdatePayload struct {
	WorkRoots           []string             `json:"work_roots"`
	RootName            string               `json:"root_name,omitempty"`
	MirrorEnabled       bool                 `json:"mirror_enabled"`
	Mode                string               `json:"mode,omitempty"`
	AllowUnrestrictedFS bool                 `json:"allow_unrestricted_fs"`
	AllowExec           bool                 `json:"allow_exec"`
	ReadOnly            bool                 `json:"read_only"`
	LegacyIDs           []string             `json:"legacy_ids,omitempty"`
	Capabilities        *ComputeCapabilities `json:"capabilities,omitempty"`
}

// WorkerUpdatedPayload acknowledges a live worker.update frame.
type WorkerUpdatedPayload struct {
	OK                  bool     `json:"ok"`
	WorkerID            string   `json:"worker_id"`
	MirrorDir           string   `json:"mirror_dir,omitempty"`
	Mode                string   `json:"mode,omitempty"`
	WorkRoots           []string `json:"work_roots,omitempty"`
	AllowUnrestrictedFS bool     `json:"allow_unrestricted_fs"`
	AllowExec           bool     `json:"allow_exec"`
	ReadOnly            bool     `json:"read_only"`
	Error               string   `json:"error,omitempty"`
}

// ControlConfigUpdate is one JSON line accepted on --control-stdin to
// hot-update a running worker process without killing or reconnecting it.
type ControlConfigUpdate struct {
	Type                string   `json:"type"`
	WorkRoots           []string `json:"work_roots"`
	MirrorDir           *string  `json:"mirror_dir,omitempty"`
	AllowUnrestrictedFS *bool    `json:"allow_unrestricted_fs,omitempty"`
	AllowExec           *bool    `json:"allow_exec,omitempty"`
	ReadOnly            *bool    `json:"read_only,omitempty"`
	LegacyIDs           []string `json:"legacy_ids,omitempty"`
}

// ComputeCapabilities advertises the node's compute, storage, and tooling features.
type ComputeCapabilities struct {
	HasGPU        bool     `json:"has_gpu"`
	HasDocker     bool     `json:"has_docker,omitempty"`
	HasConda      bool     `json:"has_conda,omitempty"`
	HasUV         bool     `json:"has_uv,omitempty"`
	AllowEnvSetup bool     `json:"allow_env_setup,omitempty"`
	WorkRoots     []string `json:"work_roots,omitempty"`
	GPUAllow      []int    `json:"gpu_allow,omitempty"`
	Labels        []string `json:"labels,omitempty"`
}

// GPUProcessTelemetry describes one active GPU process reported by nvidia-smi.
type GPUProcessTelemetry struct {
	PID          int64  `json:"pid"`
	Name         string `json:"name"`
	MemoryUsedMB int64  `json:"memory_used_mb"`
}

// GPUDeviceTelemetry describes one GPU exposed by a compute worker.
type GPUDeviceTelemetry struct {
	Index          int                   `json:"index"`
	Name           string                `json:"name"`
	MemoryUsedMB   int64                 `json:"memory_used_mb"`
	MemoryTotalMB  int64                 `json:"memory_total_mb"`
	MemoryFreeMB   int64                 `json:"memory_free_mb"`
	UtilizationPct int64                 `json:"utilization_pct"`
	TemperatureC   int64                 `json:"temperature_c,omitempty"`
	Processes      []GPUProcessTelemetry `json:"processes,omitempty"`
}

// DiskTelemetry describes free/total space on one whitelisted work root.
type DiskTelemetry struct {
	Path    string  `json:"path"`
	TotalGB float64 `json:"total_gb"`
	FreeGB  float64 `json:"free_gb"`
	UsedPct float64 `json:"used_pct"`
}

// EnvInfo describes a probed or provisioned runtime environment on the worker.
type EnvInfo struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Path     string `json:"path,omitempty"`
	Python   string `json:"python,omitempty"`
	Ready    bool   `json:"ready"`
	SpecHash string `json:"spec_hash,omitempty"`
}

// ManagedJobState describes one detached process-group job supervised by the worker.
type ManagedJobState struct {
	JobID     string `json:"job_id"`
	Status    string `json:"status"` // "running" | "completed" | "errored" | "canceled" | "unknown"
	PID       int    `json:"pid,omitempty"`
	PGID      int    `json:"pgid,omitempty"`
	ExitCode  *int   `json:"exit_code,omitempty"`
	Error     string `json:"error,omitempty"`
	LogPath   string `json:"log_path,omitempty"`
	LogTail   string `json:"log_tail,omitempty"`
	StartedAt string `json:"started_at,omitempty"`
	EndedAt   string `json:"ended_at,omitempty"`
}

// TelemetryReportPayload is pushed periodically (and on connect/probe) by compute workers.
type TelemetryReportPayload struct {
	WorkerID   string               `json:"worker_id"`
	CapturedAt string               `json:"captured_at"`
	HasGPU     bool                 `json:"has_gpu"`
	GPUs       []GPUDeviceTelemetry `json:"gpus,omitempty"`
	CPUCores   int                  `json:"cpu_cores"`
	Load1      float64              `json:"load1,omitempty"`
	CPUPct     float64              `json:"cpu_pct,omitempty"`
	RAMTotalMB int64                `json:"ram_total_mb,omitempty"`
	RAMUsedMB  int64                `json:"ram_used_mb,omitempty"`
	RAMFreeMB  int64                `json:"ram_free_mb,omitempty"`
	Disks      []DiskTelemetry      `json:"disks,omitempty"`
	ActiveJobs []ManagedJobState    `json:"active_jobs,omitempty"`
	Envs       []EnvInfo            `json:"envs,omitempty"`
	Error      string               `json:"error,omitempty"`
}

// JobLaunchPayload requests launching a detached process-group job on a compute worker.
type JobLaunchPayload struct {
	JobID      string            `json:"job_id"`
	Script     string            `json:"script,omitempty"`
	Command    string            `json:"command,omitempty"`
	WorkDir    string            `json:"work_dir,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	GPUIndices []int             `json:"gpu_indices,omitempty"`
	TimeoutMin int               `json:"timeout_minutes,omitempty"`
	Mode       string            `json:"execution_mode,omitempty"`
}

// JobLaunchedPayload acknowledges a detached compute job launch.
type JobLaunchedPayload struct {
	JobID     string `json:"job_id"`
	Status    string `json:"status"`
	PID       int    `json:"pid,omitempty"`
	PGID      int    `json:"pgid,omitempty"`
	LogPath   string `json:"log_path,omitempty"`
	StartedAt string `json:"started_at,omitempty"`
	Error     string `json:"error,omitempty"`
}

// JobPollPayload asks the worker for the live status of a detached job.
type JobPollPayload struct {
	JobID string `json:"job_id"`
}

// JobCancelPayload requests graceful SIGTERM->SIGKILL termination of a detached job.
type JobCancelPayload struct {
	JobID    string `json:"job_id"`
	GraceSec int    `json:"grace_sec,omitempty"`
}

// JobCanceledPayload acknowledges a cancel request.
type JobCanceledPayload struct {
	JobID string `json:"job_id"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// JobLogsPayload requests the tail of a detached job's log file.
type JobLogsPayload struct {
	JobID string `json:"job_id"`
	Tail  int    `json:"tail,omitempty"`
}

// JobLogsRespPayload returns log tail text for a detached job.
type JobLogsRespPayload struct {
	JobID   string `json:"job_id"`
	LogPath string `json:"log_path,omitempty"`
	Text    string `json:"text"`
	Error   string `json:"error,omitempty"`
}

// EnvEnsurePayload requests idempotent verification/installation of a named environment.
type EnvEnsurePayload struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"` // "uv" | "venv" | "conda" | "script"
	SpecHash  string `json:"spec_hash,omitempty"`
	SetupCmd  string `json:"setup_cmd,omitempty"`
	VerifyCmd string `json:"verify_cmd,omitempty"`
	WorkDir   string `json:"work_dir,omitempty"`
}

// EnvResultPayload reports the outcome of env.probe or env.ensure.
type EnvResultPayload struct {
	Name     string    `json:"name,omitempty"`
	Ready    bool      `json:"ready"`
	Cached   bool      `json:"cached,omitempty"`
	SpecHash string    `json:"spec_hash,omitempty"`
	Output   string    `json:"output,omitempty"`
	Error    string    `json:"error,omitempty"`
	Envs     []EnvInfo `json:"envs,omitempty"`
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

// ExecRunPayload requests synchronous SSH-equivalent command execution on a device.
type ExecRunPayload struct {
	Cmd        string            `json:"cmd"`
	Cwd        string            `json:"cwd,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	TimeoutSec int               `json:"timeout_sec,omitempty"`
	MaxBytes   int               `json:"max_bytes,omitempty"`
}

// ExecRunRespPayload carries the completed result of a synchronous exec.run RPC.
type ExecRunRespPayload struct {
	ExitCode   int    `json:"exit_code"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	Cwd        string `json:"cwd,omitempty"`
	DurationMS int64  `json:"duration_ms"`
	TimedOut   bool   `json:"timed_out,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
	Error      string `json:"error,omitempty"`
}

// FSStatPayload requests metadata for a single remote path.
type FSStatPayload struct {
	Path string `json:"path"`
}

// FSEntry describes one file or directory on a tunneled device.
type FSEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	Mode    string `json:"mode,omitempty"`
	ModTime string `json:"mod_time,omitempty"`
}

// FSStatRespPayload returns stat metadata for one remote path.
type FSStatRespPayload struct {
	Exists bool     `json:"exists"`
	Entry  *FSEntry `json:"entry,omitempty"`
	Error  string   `json:"error,omitempty"`
}

// FSListPayload requests directory listing at Path.
type FSListPayload struct {
	Path  string `json:"path,omitempty"`
	Limit int    `json:"limit,omitempty"`
}

// FSListRespPayload returns directory entries under Path.
type FSListRespPayload struct {
	Path      string    `json:"path"`
	Entries   []FSEntry `json:"entries"`
	Truncated bool      `json:"truncated,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// FSReadPayload requests reading a slice of a remote file.
type FSReadPayload struct {
	Path     string `json:"path"`
	Offset   int64  `json:"offset,omitempty"`
	MaxBytes int    `json:"max_bytes,omitempty"`
	Encoding string `json:"encoding,omitempty"` // "utf8" (default) | "base64"
}

// FSReadRespPayload returns file contents from a tunneled device.
type FSReadRespPayload struct {
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	Offset     int64  `json:"offset"`
	BytesRead  int    `json:"bytes_read"`
	EOF        bool   `json:"eof"`
	Encoding   string `json:"encoding"`
	Content    string `json:"content,omitempty"`
	ContentB64 string `json:"content_b64,omitempty"`
	Error      string `json:"error,omitempty"`
}

// FSWritePayload writes or appends bytes to a remote file inside allowed roots.
type FSWritePayload struct {
	Path       string `json:"path"`
	Content    string `json:"content,omitempty"`
	ContentB64 string `json:"content_b64,omitempty"`
	Mode       uint32 `json:"mode,omitempty"`
	MkdirAll   bool   `json:"mkdir_all,omitempty"`
	Append     bool   `json:"append,omitempty"`
}

// FSWriteRespPayload acknowledges a remote file write.
type FSWriteRespPayload struct {
	Path         string `json:"path"`
	BytesWritten int    `json:"bytes_written"`
	Error        string `json:"error,omitempty"`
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
