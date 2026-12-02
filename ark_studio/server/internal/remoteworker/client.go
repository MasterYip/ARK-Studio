package remoteworker

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"arkstudio/go/internal/wsock"
)

// ClientConfig configures the local zero-AI-CLI worker daemon.
type ClientConfig struct {
	ServerURL    string // e.g. https://ark.example.com
	Token        string // personal ARK agent token (arka_...)
	Dir          string // local workspace directory to expose
	WorkerID     string // optional stable worker ID (auto-derived if empty)
	Name         string // display name (defaults to hostname)
	AllowExec    bool   // allow non-blocking local command execution
	ReadOnly     bool   // if true, server edits are never written back to local dir
	SyncInterval time.Duration
	TLSConfig    *tls.Config
	Version      string
	Logf         func(format string, args ...any)
}

// Client runs on the user's computer, maintains a persistent outbound HTTPS/WSS
// connection to ARK Server, mirrors Dir bidirectionally, and executes async jobs.
type Client struct {
	cfg    ClientConfig
	mirror *MirrorEngine

	jobsMu sync.Mutex
	jobs   map[string]context.CancelFunc
}

// NewClient creates a local worker Client.
func NewClient(cfg ClientConfig) (*Client, error) {
	if strings.TrimSpace(cfg.ServerURL) == "" {
		return nil, errors.New("server URL is required")
	}
	if strings.TrimSpace(cfg.Dir) == "" {
		return nil, errors.New("workspace dir is required")
	}
	absDir, err := filepath.Abs(cfg.Dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(absDir)
	if err != nil {
		return nil, fmt.Errorf("workspace dir: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("workspace path is not a directory: %s", absDir)
	}
	cfg.Dir = absDir
	if cfg.Name == "" {
		if h, err := os.Hostname(); err == nil && h != "" {
			cfg.Name = h
		} else {
			cfg.Name = "local-pc"
		}
	}
	if cfg.WorkerID == "" {
		cfg.WorkerID = sanitizeID(cfg.Name+"-"+filepath.Base(absDir), randomID("wk_"))
	} else {
		cfg.WorkerID = sanitizeID(cfg.WorkerID, randomID("wk_"))
	}
	if cfg.SyncInterval <= 0 {
		cfg.SyncInterval = defaultSyncInterval
	}
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	return &Client{
		cfg:    cfg,
		mirror: NewMirrorEngine(absDir),
		jobs:   map[string]context.CancelFunc{},
	}, nil
}

// WorkerWSURL converts an HTTP(S) ARK server base URL into the worker WSS URL.
func WorkerWSURL(serverURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(serverURL))
	if err != nil {
		return "", err
	}
	switch strings.ToLower(u.Scheme) {
	case "https", "wss":
		u.Scheme = "wss"
	case "http", "ws":
		u.Scheme = "ws"
	default:
		return "", fmt.Errorf("unsupported server scheme %q", u.Scheme)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/api/agent/v1/workers/ws"
	u.RawQuery = ""
	return u.String(), nil
}

// Run connects to the server and keeps reconnecting with exponential backoff
// until ctx is canceled.
func (c *Client) Run(ctx context.Context) error {
	backoff := time.Second
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := c.RunOnce(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c.cfg.Logf("disconnected (%v); reconnecting in %s...", err, backoff)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		if backoff < 15*time.Second {
			backoff *= 2
			if backoff > 15*time.Second {
				backoff = 15 * time.Second
			}
		}
	}
}

// RunOnce performs one connection lifecycle until disconnected or ctx canceled.
func (c *Client) RunOnce(ctx context.Context) error {
	wsURL, err := WorkerWSURL(c.cfg.ServerURL)
	if err != nil {
		return err
	}
	hdr := map[string]string{}
	if tok := strings.TrimSpace(c.cfg.Token); tok != "" {
		hdr["Authorization"] = "Bearer " + tok
	}
	conn, err := wsock.Dial(ctx, wsURL, &wsock.DialOptions{
		Headers:   hdr,
		TLSConfig: c.cfg.TLSConfig,
		MaxSize:   MaxMessageBytes,
	})
	if err != nil {
		return err
	}
	defer conn.Close(wsock.CloseNormal, "") //nolint:errcheck

	// 1. Send hello.
	helloBytes, err := encodeEnvelope(MsgHello, "hello", HelloPayload{
		WorkerID:  c.cfg.WorkerID,
		Name:      c.cfg.Name,
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		RootName:  filepath.Base(c.cfg.Dir),
		AllowExec: c.cfg.AllowExec,
		ReadOnly:  c.cfg.ReadOnly,
		Version:   c.cfg.Version,
	})
	if err != nil {
		return err
	}
	if err := conn.WriteMessage(wsock.OpText, helloBytes); err != nil {
		return err
	}

	// 2. Expect welcome.
	op, raw, err := conn.ReadMessage()
	if err != nil {
		return fmt.Errorf("read welcome: %w", err)
	}
	if op != wsock.OpText {
		return errors.New("expected text welcome")
	}
	var env Envelope
	if err := json.Unmarshal(raw, &env); err != nil || env.Type != MsgWelcome {
		return fmt.Errorf("expected welcome, got %q", env.Type)
	}
	var welcome WelcomePayload
	_ = json.Unmarshal(env.Payload, &welcome)
	c.cfg.Logf("connected as %s -> server mirror %s (exec=%v, ro=%v)", welcome.WorkerID, welcome.MirrorDir, c.cfg.AllowExec, c.cfg.ReadOnly)

	// 3. Scan local tree and push initial authoritative manifest.
	filesMap, skipped, err := c.mirror.Scan()
	if err != nil {
		return err
	}
	c.mirror.Seed(filesMap)
	manifestList := make([]FileMeta, 0, len(filesMap))
	for _, fm := range filesMap {
		manifestList = append(manifestList, fm)
	}
	if skipped > 0 {
		c.cfg.Logf("mirror scan: %d files tracked (%d skipped > %d MiB)", len(manifestList), skipped, MaxFileBytes/(1<<20))
	}

	sendCh := make(chan []byte, 256)
	stopCh := make(chan struct{})
	enqueue := func(typ, id string, payload any) {
		b, err := encodeEnvelope(typ, id, payload)
		if err != nil {
			return
		}
		select {
		case sendCh <- b:
		case <-stopCh:
		case <-ctx.Done():
		}
	}

	enqueue(MsgSyncManifest, "init", ManifestPayload{
		Authoritative: true,
		Files:         manifestList,
	})

	// Writer goroutine.
	writeDone := make(chan struct{})
	go func() {
		defer close(writeDone)
		for {
			select {
			case <-ctx.Done():
				return
			case <-stopCh:
				return
			case msg := <-sendCh:
				if err := conn.WriteMessage(wsock.OpText, msg); err != nil {
					conn.Close(wsock.CloseGoingAway, "write error") //nolint:errcheck
					return
				}
			}
		}
	}()

	// Local mirror watcher goroutine (pushes local IDE edits to server mirror).
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		ticker := time.NewTicker(c.cfg.SyncInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-stopCh:
				return
			case <-ticker.C:
				changed, deleted, err := c.mirror.Diff()
				if err != nil {
					continue
				}
				for _, meta := range changed {
					put, err := c.mirror.ReadForPut(meta.Path)
					if err != nil {
						continue
					}
					enqueue(MsgSyncPut, "", put)
				}
				for _, rel := range deleted {
					enqueue(MsgSyncDelete, "", SyncDeletePayload{Path: rel})
				}
			}
		}
	}()

	// Cancel connection when ctx ends.
	go func() {
		select {
		case <-ctx.Done():
			conn.Close(wsock.CloseNormal, "shutdown") //nolint:errcheck
		case <-stopCh:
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
		c.handleServerMessage(ctx, in, enqueue)
	}

	close(stopCh)
	c.cancelAllJobs()
	<-writeDone
	<-watchDone
	return readErr
}

func (c *Client) handleServerMessage(ctx context.Context, in Envelope, enqueue func(string, string, any)) {
	switch in.Type {
	case MsgPing:
		enqueue(MsgPong, in.ID, nil)
	case MsgSyncRequest:
		var req SyncRequestPayload
		if err := json.Unmarshal(in.Payload, &req); err != nil {
			return
		}
		for _, rel := range req.Paths {
			put, err := c.mirror.ReadForPut(rel)
			if err != nil {
				continue
			}
			enqueue(MsgSyncPut, "", put)
		}
	case MsgSyncPut:
		if c.cfg.ReadOnly {
			return
		}
		var p SyncPutPayload
		if err := json.Unmarshal(in.Payload, &p); err != nil {
			return
		}
		if err := c.mirror.ApplyPut(p); err != nil {
			c.cfg.Logf("sync.put %s failed: %v", p.Path, err)
			enqueue(MsgSyncAck, in.ID, SyncAckPayload{Path: p.Path, Error: err.Error()})
			return
		}
		enqueue(MsgSyncAck, in.ID, SyncAckPayload{Path: p.Path, SHA256: p.SHA256})
	case MsgSyncDelete:
		if c.cfg.ReadOnly {
			return
		}
		var d SyncDeletePayload
		if err := json.Unmarshal(in.Payload, &d); err != nil {
			return
		}
		if err := c.mirror.ApplyDelete(d.Path); err != nil {
			enqueue(MsgSyncAck, in.ID, SyncAckPayload{Path: d.Path, Error: err.Error()})
			return
		}
		enqueue(MsgSyncAck, in.ID, SyncAckPayload{Path: d.Path})
	case MsgExecStart:
		var req ExecStartPayload
		if err := json.Unmarshal(in.Payload, &req); err != nil {
			return
		}
		go c.runAsyncJob(ctx, req, enqueue)
	case MsgExecKill:
		var req ExecKillPayload
		if err := json.Unmarshal(in.Payload, &req); err != nil {
			return
		}
		c.jobsMu.Lock()
		cancel := c.jobs[req.JobID]
		c.jobsMu.Unlock()
		if cancel != nil {
			cancel()
		}
	}
}

func (c *Client) runAsyncJob(parent context.Context, req ExecStartPayload, enqueue func(string, string, any)) {
	started := time.Now()
	if !c.cfg.AllowExec {
		enqueue(MsgExecExit, req.JobID, ExecExitPayload{
			JobID:    req.JobID,
			ExitCode: -1,
			Error:    "remote command execution is disabled (--no-exec)",
		})
		return
	}
	workDir, err := SafeSubdir(c.cfg.Dir, req.CwdRel)
	if err != nil {
		enqueue(MsgExecExit, req.JobID, ExecExitPayload{
			JobID:    req.JobID,
			ExitCode: -1,
			Error:    err.Error(),
		})
		return
	}

	var jobCtx context.Context
	var cancel context.CancelFunc
	if req.TimeoutSec > 0 {
		jobCtx, cancel = context.WithTimeout(parent, time.Duration(req.TimeoutSec)*time.Second)
	} else {
		jobCtx, cancel = context.WithCancel(parent)
	}
	var killedByReq atomic.Bool
	cancelWrap := func() {
		killedByReq.Store(true)
		cancel()
	}

	c.jobsMu.Lock()
	c.jobs[req.JobID] = cancelWrap
	c.jobsMu.Unlock()
	defer func() {
		c.jobsMu.Lock()
		delete(c.jobs, req.JobID)
		c.jobsMu.Unlock()
		cancel()
	}()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(jobCtx, "cmd", "/C", req.Cmd)
	} else {
		cmd = exec.CommandContext(jobCtx, "sh", "-c", req.Cmd)
	}
	cmd.Dir = workDir
	if len(req.Env) > 0 {
		env := os.Environ()
		for k, v := range req.Env {
			env = append(env, k+"="+v)
		}
		cmd.Env = env
	}

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		enqueue(MsgExecExit, req.JobID, ExecExitPayload{JobID: req.JobID, ExitCode: -1, Error: err.Error()})
		return
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		enqueue(MsgExecExit, req.JobID, ExecExitPayload{JobID: req.JobID, ExitCode: -1, Error: err.Error()})
		return
	}
	if err := cmd.Start(); err != nil {
		enqueue(MsgExecExit, req.JobID, ExecExitPayload{JobID: req.JobID, ExitCode: -1, Error: err.Error()})
		return
	}
	enqueue(MsgExecStarted, req.JobID, ExecStartedPayload{JobID: req.JobID, PID: cmd.Process.Pid})

	var wg sync.WaitGroup
	streamPipe := func(name string, r io.Reader) {
		defer wg.Done()
		buf := make([]byte, 8192)
		for {
			n, rerr := r.Read(buf)
			if n > 0 {
				enqueue(MsgExecOutput, req.JobID, ExecOutputPayload{
					JobID:  req.JobID,
					Stream: name,
					Data:   string(buf[:n]),
				})
			}
			if rerr != nil {
				return
			}
		}
	}
	wg.Add(2)
	go streamPipe("stdout", stdoutPipe)
	go streamPipe("stderr", stderrPipe)
	wg.Wait()

	waitErr := cmd.Wait()
	dur := time.Since(started).Milliseconds()
	exitPayload := ExecExitPayload{
		JobID:      req.JobID,
		DurationMS: dur,
	}
	if errors.Is(jobCtx.Err(), context.DeadlineExceeded) {
		exitPayload.TimedOut = true
		exitPayload.ExitCode = -1
		exitPayload.Error = "command timed out"
	} else if killedByReq.Load() {
		exitPayload.Killed = true
		exitPayload.ExitCode = -1
		exitPayload.Error = "killed by request"
	} else if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			exitPayload.ExitCode = exitErr.ExitCode()
		} else {
			exitPayload.ExitCode = -1
			exitPayload.Error = waitErr.Error()
		}
	}
	enqueue(MsgExecExit, req.JobID, exitPayload)
}

func (c *Client) cancelAllJobs() {
	c.jobsMu.Lock()
	defer c.jobsMu.Unlock()
	for id, cancel := range c.jobs {
		cancel()
		delete(c.jobs, id)
	}
}
