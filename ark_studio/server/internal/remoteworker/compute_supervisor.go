// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package remoteworker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ComputeSupervisorConfig configures the detached compute job & telemetry engine
// running inside a compute/hybrid ark-worker.
type ComputeSupervisorConfig struct {
	WorkerID      string
	StateDir      string
	WorkRoots     []string
	GPUAllow      []int
	Labels        []string
	AllowExec     bool
	AllowEnvSetup bool
	// GPUProbeFn optionally overrides local nvidia-smi probing (for unit tests).
	GPUProbeFn func(ctx context.Context) ([]GPUDeviceTelemetry, bool, error)
}

// ComputeSupervisor manages detached setsid compute jobs, local telemetry
// collection, work-root sandboxing, and declarative environment provisioning.
type ComputeSupervisor struct {
	cfg      ComputeSupervisorConfig
	roots    []string
	gpuAllow map[int]bool

	mu       sync.Mutex
	onChange func(ManagedJobState)
}

// NewComputeSupervisor initializes state directories and canonicalizes work roots.
func NewComputeSupervisor(cfg ComputeSupervisorConfig) (*ComputeSupervisor, error) {
	if strings.TrimSpace(cfg.StateDir) == "" {
		home, _ := os.UserHomeDir()
		if home == "" {
			home = os.TempDir()
		}
		cfg.StateDir = filepath.Join(home, ".ark-worker")
	}
	absState, err := filepath.Abs(cfg.StateDir)
	if err != nil {
		return nil, fmt.Errorf("state dir: %w", err)
	}
	cfg.StateDir = absState
	if err := os.MkdirAll(filepath.Join(cfg.StateDir, "jobs"), 0o755); err != nil {
		return nil, fmt.Errorf("create jobs dir: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(cfg.StateDir, "envs"), 0o755); err != nil {
		return nil, fmt.Errorf("create envs dir: %w", err)
	}

	var roots []string
	seen := map[string]bool{}
	for _, r := range cfg.WorkRoots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		abs, err := filepath.Abs(r)
		if err != nil {
			continue
		}
		if resolved, err := filepath.EvalSymlinks(abs); err == nil {
			abs = resolved
		}
		if !seen[abs] {
			seen[abs] = true
			roots = append(roots, abs)
		}
	}
	if len(roots) == 0 {
		cwd, _ := os.Getwd()
		if cwd != "" {
			if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
				cwd = resolved
			}
			roots = []string{cwd}
		}
	}

	var allow map[int]bool
	if len(cfg.GPUAllow) > 0 {
		allow = map[int]bool{}
		for _, idx := range cfg.GPUAllow {
			if idx >= 0 {
				allow[idx] = true
			}
		}
	}

	return &ComputeSupervisor{
		cfg:      cfg,
		roots:    roots,
		gpuAllow: allow,
	}, nil
}

// SetOnJobChange registers a callback invoked when a managed job finishes.
func (s *ComputeSupervisor) SetOnJobChange(fn func(ManagedJobState)) {
	s.mu.Lock()
	s.onChange = fn
	s.mu.Unlock()
}

// Capabilities reports static and probed tool/hardware capabilities for HelloPayload.
func (s *ComputeSupervisor) Capabilities(ctx context.Context) ComputeCapabilities {
	gpus, hasGPU, _ := s.probeGPUs(ctx)
	if len(gpus) > 0 {
		hasGPU = true
	}
	_, hasDocker := lookPath("docker")
	_, hasConda := lookPath("conda")
	if !hasConda {
		_, hasConda = lookPath("micromamba")
	}
	_, hasUV := lookPath("uv")
	return ComputeCapabilities{
		HasGPU:        hasGPU,
		HasDocker:     hasDocker,
		HasConda:      hasConda,
		HasUV:         hasUV,
		AllowEnvSetup: s.cfg.AllowEnvSetup,
		WorkRoots:     append([]string(nil), s.roots...),
		GPUAllow:      append([]int(nil), s.cfg.GPUAllow...),
		Labels:        append([]string(nil), s.cfg.Labels...),
	}
}

func lookPath(name string) (string, bool) {
	p, err := exec.LookPath(name)
	return p, err == nil && p != ""
}

// ValidateWorkDir enforces that workDir lies within one of the configured work roots.
func (s *ComputeSupervisor) ValidateWorkDir(raw string) (string, error) {
	dir := strings.TrimSpace(raw)
	if dir == "" {
		if len(s.roots) == 0 {
			return "", errors.New("no work_roots configured on compute worker")
		}
		return s.roots[0], nil
	}
	if !filepath.IsAbs(dir) {
		if len(s.roots) == 0 {
			return "", errors.New("relative work_dir requires configured work_roots")
		}
		dir = filepath.Join(s.roots[0], dir)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("invalid work_dir: %w", err)
	}
	resolved := resolveExistingPrefix(abs)
	for _, root := range s.roots {
		rel, err := filepath.Rel(root, resolved)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return resolved, nil
		}
	}
	return "", fmt.Errorf("work_dir %q is outside allowed work_roots %v", raw, s.roots)
}

func resolveExistingPrefix(p string) string {
	cur := filepath.Clean(p)
	var tail []string
	for {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				r = filepath.Join(r, tail[i])
			}
			return filepath.Clean(r)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(p)
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func (s *ComputeSupervisor) jobDir(jobID string) string {
	return filepath.Join(s.cfg.StateDir, "jobs", sanitizeID(jobID, "job"))
}

func (s *ComputeSupervisor) statusFile(jobID string) string {
	return filepath.Join(s.jobDir(jobID), "status.json")
}

func (s *ComputeSupervisor) writeStatus(st ManagedJobState) error {
	dir := s.jobDir(st.JobID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.statusFile(st.JobID) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.statusFile(st.JobID))
}

func (s *ComputeSupervisor) readStatus(jobID string) (ManagedJobState, bool) {
	raw, err := os.ReadFile(s.statusFile(jobID))
	if err != nil {
		return ManagedJobState{}, false
	}
	var st ManagedJobState
	if err := json.Unmarshal(raw, &st); err != nil {
		return ManagedJobState{}, false
	}
	if st.JobID == "" {
		st.JobID = jobID
	}
	return st, true
}

// Launch starts a detached setsid compute job that survives WebSocket disconnects.
func (s *ComputeSupervisor) Launch(req JobLaunchPayload) (JobLaunchedPayload, error) {
	if !s.cfg.AllowExec {
		return JobLaunchedPayload{JobID: req.JobID, Status: "errored", Error: "remote compute execution disabled (--no-exec)"},
			errors.New("remote compute execution disabled (--no-exec)")
	}
	jobID := sanitizeID(req.JobID, "")
	if jobID == "" {
		return JobLaunchedPayload{Status: "errored", Error: "job_id is required"}, errors.New("job_id is required")
	}
	if s.gpuAllow != nil {
		for _, idx := range req.GPUIndices {
			if !s.gpuAllow[idx] {
				err := fmt.Errorf("requested GPU %d is not in worker gpu_allow", idx)
				return JobLaunchedPayload{JobID: jobID, Status: "errored", Error: err.Error()}, err
			}
		}
	}
	workDir, err := s.ValidateWorkDir(req.WorkDir)
	if err != nil {
		return JobLaunchedPayload{JobID: jobID, Status: "errored", Error: err.Error()}, err
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return JobLaunchedPayload{JobID: jobID, Status: "errored", Error: err.Error()}, err
	}

	dir := s.jobDir(jobID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return JobLaunchedPayload{JobID: jobID, Status: "errored", Error: err.Error()}, err
	}
	scriptPath := filepath.Join(dir, "run.sh")
	logPath := filepath.Join(dir, "output.log")
	exitPath := filepath.Join(dir, "exit_code")
	_ = os.Remove(exitPath)

	script := strings.TrimSpace(req.Script)
	if script == "" {
		cmdText := strings.TrimSpace(req.Command)
		if cmdText == "" {
			err := errors.New("either script or command is required")
			return JobLaunchedPayload{JobID: jobID, Status: "errored", Error: err.Error()}, err
		}
		var lines []string
		lines = append(lines, "#!/usr/bin/env bash", "set -o pipefail")
		lines = append(lines, fmt.Sprintf("cd %s || exit 1", shellQuote(workDir)))
		lines = append(lines, cmdText)
		script = strings.Join(lines, "\n") + "\n"
	} else {
		script = strings.ReplaceAll(script, "\r\n", "\n") + "\n"
	}

	// Wrap script execution so exit_code is persisted atomically even if ark-worker
	// restarts while the job is running.
	wrapperPath := filepath.Join(dir, "wrapper.sh")
	if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil {
		return JobLaunchedPayload{JobID: jobID, Status: "errored", Error: err.Error()}, err
	}
	wrapper := fmt.Sprintf("#!/usr/bin/env bash\nbash %s\nrc=$?\nprintf '%%d\\n' \"$rc\" > %s.tmp && mv %s.tmp %s\nexit \"$rc\"\n",
		shellQuote(scriptPath), shellQuote(exitPath), shellQuote(exitPath), shellQuote(exitPath))
	if err := os.WriteFile(wrapperPath, []byte(wrapper), 0o700); err != nil {
		return JobLaunchedPayload{JobID: jobID, Status: "errored", Error: err.Error()}, err
	}

	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return JobLaunchedPayload{JobID: jobID, Status: "errored", Error: err.Error()}, err
	}

	// Intentionally NOT bound to any WebSocket context so jobs survive disconnects.
	cmd := exec.Command("bash", wrapperPath)
	cmd.Dir = workDir
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	detachProcessGroup(cmd)

	env := os.Environ()
	env = append(env, "ARK_GPU_JOB_ID="+jobID)
	if strings.ToLower(strings.TrimSpace(req.Mode)) != "direct" && len(req.GPUIndices) > 0 {
		parts := make([]string, len(req.GPUIndices))
		for i, idx := range req.GPUIndices {
			parts[i] = strconv.Itoa(idx)
		}
		env = append(env, "CUDA_VISIBLE_DEVICES="+strings.Join(parts, ","))
	}
	keys := make([]string, 0, len(req.Env))
	for k := range req.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if k != "" {
			env = append(env, k+"="+req.Env[k])
		}
	}
	cmd.Env = env

	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return JobLaunchedPayload{JobID: jobID, Status: "errored", Error: err.Error()}, err
	}
	pid := cmd.Process.Pid
	startedAt := time.Now().UTC().Format(time.RFC3339)
	st := ManagedJobState{
		JobID:     jobID,
		Status:    "running",
		PID:       pid,
		PGID:      pid,
		LogPath:   logPath,
		StartedAt: startedAt,
	}
	_ = s.writeStatus(st)

	go func() {
		defer logFile.Close()
		var timer *time.Timer
		if req.TimeoutMin > 0 {
			timer = time.AfterFunc(time.Duration(req.TimeoutMin)*time.Minute, func() {
				_ = terminateProcessGroup(pid)
				time.AfterFunc(5*time.Second, func() { _ = killProcessGroup(pid) })
			})
		}
		waitErr := cmd.Wait()
		if timer != nil {
			timer.Stop()
		}
		rc := 0
		if waitErr != nil {
			var exitErr *exec.ExitError
			if errors.As(waitErr, &exitErr) {
				rc = exitErr.ExitCode()
			} else {
				rc = -1
			}
		}
		final, ok := s.readStatus(jobID)
		if !ok {
			final = st
		}
		if final.Status != "canceled" {
			if rc == 0 {
				final.Status = "completed"
			} else {
				final.Status = "errored"
				if final.Error == "" {
					final.Error = fmt.Sprintf("exited with code %d", rc)
				}
			}
		}
		final.ExitCode = &rc
		final.EndedAt = time.Now().UTC().Format(time.RFC3339)
		final.LogTail = readTailText(logPath, 40)
		_ = s.writeStatus(final)

		s.mu.Lock()
		cb := s.onChange
		s.mu.Unlock()
		if cb != nil {
			cb(final)
		}
	}()

	return JobLaunchedPayload{
		JobID:   jobID,
		Status:  "running",
		PID:     pid,
		PGID:    pid,
		LogPath: logPath,
	}, nil
}

// Poll returns the live reconciled state of a supervised detached job.
func (s *ComputeSupervisor) Poll(jobID string) ManagedJobState {
	st, ok := s.readStatus(jobID)
	if !ok {
		return ManagedJobState{JobID: jobID, Status: "unknown", Error: "job not found on worker"}
	}
	if st.Status == "running" {
		// Check exit_code file written by wrapper.sh first (handles post-restart reconciliation).
		exitPath := filepath.Join(s.jobDir(jobID), "exit_code")
		if raw, err := os.ReadFile(exitPath); err == nil {
			if rc, perr := strconv.Atoi(strings.TrimSpace(string(raw))); perr == nil {
				st.ExitCode = &rc
				if rc == 0 {
					st.Status = "completed"
				} else {
					st.Status = "errored"
					if st.Error == "" {
						st.Error = fmt.Sprintf("exited with code %d", rc)
					}
				}
				if st.EndedAt == "" {
					st.EndedAt = time.Now().UTC().Format(time.RFC3339)
				}
				st.LogTail = readTailText(st.LogPath, 40)
				_ = s.writeStatus(st)
				return st
			}
		}
		if st.PID > 0 && !processAlive(st.PID) {
			st.Status = "errored"
			if st.Error == "" {
				st.Error = "process exited without status"
			}
			if st.EndedAt == "" {
				st.EndedAt = time.Now().UTC().Format(time.RFC3339)
			}
			st.LogTail = readTailText(st.LogPath, 40)
			_ = s.writeStatus(st)
			return st
		}
	}
	st.LogTail = readTailText(st.LogPath, 40)
	return st
}

// Cancel terminates a detached job's entire process group (SIGTERM -> grace -> SIGKILL).
func (s *ComputeSupervisor) Cancel(jobID string, graceSec int) error {
	st, ok := s.readStatus(jobID)
	if !ok {
		return nil
	}
	if graceSec <= 0 {
		graceSec = 5
	}
	st.Status = "canceled"
	st.EndedAt = time.Now().UTC().Format(time.RFC3339)
	_ = s.writeStatus(st)

	pgid := st.PGID
	if pgid <= 0 {
		pgid = st.PID
	}
	if pgid > 0 && processAlive(st.PID) {
		_ = terminateProcessGroup(pgid)
		deadline := time.Now().Add(time.Duration(graceSec) * time.Second)
		for time.Now().Before(deadline) {
			if !processAlive(st.PID) {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if processAlive(st.PID) {
			_ = killProcessGroup(pgid)
		}
	}
	return nil
}

// Logs reads the trailing lines of a supervised job's log file.
func (s *ComputeSupervisor) Logs(jobID string, tail int) JobLogsRespPayload {
	if tail <= 0 {
		tail = 200
	}
	if tail > 2000 {
		tail = 2000
	}
	st, ok := s.readStatus(jobID)
	if !ok {
		return JobLogsRespPayload{JobID: jobID, Error: "job not found on worker"}
	}
	return JobLogsRespPayload{
		JobID:   jobID,
		LogPath: st.LogPath,
		Text:    readTailText(st.LogPath, tail),
	}
}

// ReconcileJobs scans all jobs under stateDir/jobs and returns current states.
func (s *ComputeSupervisor) ReconcileJobs() []ManagedJobState {
	entries, err := os.ReadDir(filepath.Join(s.cfg.StateDir, "jobs"))
	if err != nil {
		return nil
	}
	var out []ManagedJobState
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		st := s.Poll(e.Name())
		if st.Status != "unknown" {
			out = append(out, st)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].JobID < out[j].JobID })
	return out
}

// ProbeTelemetry collects live GPU, CPU, RAM, Disk, Env, and ManagedJob telemetry.
func (s *ComputeSupervisor) ProbeTelemetry(ctx context.Context) TelemetryReportPayload {
	report := TelemetryReportPayload{
		WorkerID:   s.cfg.WorkerID,
		CapturedAt: time.Now().UTC().Format(time.RFC3339),
		CPUCores:   runtime.NumCPU(),
		ActiveJobs: s.ReconcileJobs(),
		Envs:       s.ListEnvs(),
	}
	gpus, hasGPU, err := s.probeGPUs(ctx)
	report.HasGPU = hasGPU || len(gpus) > 0
	report.GPUs = gpus
	if err != nil {
		report.Error = err.Error()
	}
	report.Load1, report.CPUPct = readLoadStats(report.CPUCores)
	report.RAMTotalMB, report.RAMUsedMB, report.RAMFreeMB = readMemoryStats()
	for _, root := range s.roots {
		if total, free, pct, ok := diskFreeStats(root); ok {
			report.Disks = append(report.Disks, DiskTelemetry{
				Path:    root,
				TotalGB: math.Round(total*10) / 10,
				FreeGB:  math.Round(free*10) / 10,
				UsedPct: math.Round(pct*10) / 10,
			})
		}
	}
	return report
}

func (s *ComputeSupervisor) probeGPUs(ctx context.Context) ([]GPUDeviceTelemetry, bool, error) {
	if s.cfg.GPUProbeFn != nil {
		gpus, hasGPU, err := s.cfg.GPUProbeFn(ctx)
		return s.filterAllowedGPUs(gpus), hasGPU, err
	}
	if _, ok := lookPath("nvidia-smi"); !ok {
		return nil, false, nil
	}
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(pctx, "nvidia-smi",
		"--query-gpu=index,name,memory.used,memory.total,utilization.gpu,temperature.gpu",
		"--format=csv,noheader,nounits").Output()
	if err != nil {
		return nil, true, fmt.Errorf("nvidia-smi: %w", err)
	}
	var gpus []GPUDeviceTelemetry
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		parts := strings.Split(sc.Text(), ",")
		if len(parts) < 5 {
			continue
		}
		idx, err := strconv.Atoi(strings.TrimSpace(parts[0]))
		if err != nil {
			continue
		}
		name := strings.TrimSpace(parts[1])
		used := parseInt64Loose(parts[2])
		total := parseInt64Loose(parts[3])
		util := parseInt64Loose(parts[4])
		temp := int64(0)
		if len(parts) > 5 {
			temp = parseInt64Loose(parts[5])
		}
		free := total - used
		if free < 0 {
			free = 0
		}
		gpus = append(gpus, GPUDeviceTelemetry{
			Index:          idx,
			Name:           name,
			MemoryUsedMB:   used,
			MemoryTotalMB:  total,
			MemoryFreeMB:   free,
			UtilizationPct: util,
			TemperatureC:   temp,
		})
	}
	return s.filterAllowedGPUs(gpus), len(gpus) > 0, nil
}

func (s *ComputeSupervisor) filterAllowedGPUs(in []GPUDeviceTelemetry) []GPUDeviceTelemetry {
	if s.gpuAllow == nil {
		return in
	}
	out := make([]GPUDeviceTelemetry, 0, len(in))
	for _, g := range in {
		if s.gpuAllow[g.Index] {
			out = append(out, g)
		}
	}
	return out
}

// ListEnvs returns cached environment manifests recorded under stateDir/envs.
func (s *ComputeSupervisor) ListEnvs() []EnvInfo {
	entries, err := os.ReadDir(filepath.Join(s.cfg.StateDir, "envs"))
	if err != nil {
		return nil
	}
	var out []EnvInfo
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.cfg.StateDir, "envs", e.Name()))
		if err != nil {
			continue
		}
		var info EnvInfo
		if json.Unmarshal(raw, &info) == nil && info.Name != "" {
			out = append(out, info)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// EnsureEnv runs idempotent verification and optional provisioning of a named environment.
func (s *ComputeSupervisor) EnsureEnv(ctx context.Context, req EnvEnsurePayload) EnvResultPayload {
	name := sanitizeID(req.Name, "")
	if name == "" {
		return EnvResultPayload{Ready: false, Error: "env name is required"}
	}
	manifestPath := filepath.Join(s.cfg.StateDir, "envs", name+".json")
	if req.SpecHash != "" {
		if raw, err := os.ReadFile(manifestPath); err == nil {
			var prev EnvInfo
			if json.Unmarshal(raw, &prev) == nil && prev.Ready && prev.SpecHash == req.SpecHash {
				if strings.TrimSpace(req.VerifyCmd) == "" || s.runEnvCmd(ctx, req.WorkDir, req.VerifyCmd) == nil {
					return EnvResultPayload{Name: name, Ready: true, Cached: true, SpecHash: req.SpecHash}
				}
			}
		}
	}
	if !s.cfg.AllowEnvSetup {
		return EnvResultPayload{
			Name:  name,
			Ready: false,
			Error: "environment provisioning is disabled on this worker (start with --allow-env-setup)",
		}
	}
	workDir, err := s.ValidateWorkDir(req.WorkDir)
	if err != nil {
		return EnvResultPayload{Name: name, Ready: false, Error: err.Error()}
	}
	var outBuf bytes.Buffer
	if strings.TrimSpace(req.SetupCmd) != "" {
		cmd := exec.CommandContext(ctx, "bash", "-lc", req.SetupCmd)
		cmd.Dir = workDir
		cmd.Stdout = &outBuf
		cmd.Stderr = &outBuf
		if err := cmd.Run(); err != nil {
			return EnvResultPayload{Name: name, Ready: false, Output: tailString(outBuf.String(), 4000), Error: err.Error()}
		}
	}
	if strings.TrimSpace(req.VerifyCmd) != "" {
		if err := s.runEnvCmd(ctx, workDir, req.VerifyCmd); err != nil {
			return EnvResultPayload{Name: name, Ready: false, Output: tailString(outBuf.String(), 4000), Error: "verify failed: " + err.Error()}
		}
	}
	info := EnvInfo{
		Name:     name,
		Kind:     strings.TrimSpace(req.Kind),
		Path:     workDir,
		Ready:    true,
		SpecHash: req.SpecHash,
	}
	if b, err := json.MarshalIndent(info, "", "  "); err == nil {
		_ = os.WriteFile(manifestPath, b, 0o644)
	}
	return EnvResultPayload{
		Name:     name,
		Ready:    true,
		Cached:   false,
		SpecHash: req.SpecHash,
		Output:   tailString(outBuf.String(), 4000),
	}
}

func (s *ComputeSupervisor) runEnvCmd(ctx context.Context, workDir, command string) error {
	dir, err := s.ValidateWorkDir(workDir)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "bash", "-lc", command)
	cmd.Dir = dir
	return cmd.Run()
}

func readLoadStats(cores int) (load1, cpuPct float64) {
	raw, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0, 0
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return 0, 0
	}
	l1, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, 0
	}
	pct := 0.0
	if cores > 0 {
		pct = math.Min(100.0, (l1/float64(cores))*100.0)
	}
	return math.Round(l1*100) / 100, math.Round(pct*10) / 10
}

func readMemoryStats() (totalMB, usedMB, freeMB int64) {
	raw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0, 0
	}
	var totalKB, availKB int64
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "MemTotal:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				totalKB, _ = strconv.ParseInt(fields[1], 10, 64)
			}
		} else if strings.HasPrefix(line, "MemAvailable:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				availKB, _ = strconv.ParseInt(fields[1], 10, 64)
			}
		}
	}
	totalMB = totalKB / 1024
	freeMB = availKB / 1024
	usedMB = totalMB - freeMB
	if usedMB < 0 {
		usedMB = 0
	}
	return totalMB, usedMB, freeMB
}

func parseInt64Loose(s string) int64 {
	s = strings.TrimSpace(s)
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return int64(math.Round(f))
	}
	return 0
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func readTailText(path string, maxLines int) string {
	if path == "" || maxLines <= 0 {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	const maxRead = 256 << 10
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	size := st.Size()
	start := int64(0)
	if size > maxRead {
		start = size - maxRead
	}
	if _, err := f.Seek(start, 0); err != nil {
		return ""
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.Join(lines, "\n")
}

func tailString(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	return s[len(s)-maxBytes:]
}
