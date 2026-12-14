// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package remoteworker

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultCancelGrace        = 5 * time.Second
	defaultPostExitGrace      = 1 * time.Second
	sigkillWaitBudget         = 2 * time.Second
	pgidPollInterval          = 25 * time.Millisecond
	maxReconciledTerminalJobs = 32
	maxTelemetryLogTailBytes  = 4 << 10 // 4 KiB per job in telemetry reports
)

type jobWaiter struct {
	pid  int
	done chan struct{}
}

func (s *ComputeSupervisor) registerJobWaiter(jobID string, pid int) *jobWaiter {
	key := sanitizeID(jobID, "job")
	w := &jobWaiter{pid: pid, done: make(chan struct{})}
	s.mu.Lock()
	if s.waiters == nil {
		s.waiters = map[string]*jobWaiter{}
	}
	s.waiters[key] = w
	s.mu.Unlock()
	return w
}

func (s *ComputeSupervisor) finishJobWaiter(jobID string, w *jobWaiter) {
	if w == nil {
		return
	}
	key := sanitizeID(jobID, "job")
	s.mu.Lock()
	if s.waiters[key] == w {
		delete(s.waiters, key)
	}
	s.mu.Unlock()
	close(w.done)
}

func (s *ComputeSupervisor) awaitJobWaiter(jobID string, pid int, budget time.Duration) {
	key := sanitizeID(jobID, "job")
	s.mu.Lock()
	w := s.waiters[key]
	s.mu.Unlock()
	if w == nil || (pid > 0 && w.pid != pid) {
		return
	}
	select {
	case <-w.done:
	case <-time.After(budget):
	}
}

func (s *ComputeSupervisor) lockJob(jobID string) func() {
	key := sanitizeID(jobID, "job")
	s.mu.Lock()
	if s.jobLocks == nil {
		s.jobLocks = map[string]*sync.Mutex{}
	}
	jm := s.jobLocks[key]
	if jm == nil {
		jm = &sync.Mutex{}
		s.jobLocks[key] = jm
	}
	s.mu.Unlock()
	jm.Lock()
	return jm.Unlock
}

func (s *ComputeSupervisor) cancelGraceDuration(graceSec int) time.Duration {
	if graceSec > 0 {
		return time.Duration(graceSec) * time.Second
	}
	if s.CancelGrace > 0 {
		return s.CancelGrace
	}
	return defaultCancelGrace
}

func (s *ComputeSupervisor) postExitGraceDuration() time.Duration {
	if s.PostExitGrace > 0 {
		return s.PostExitGrace
	}
	return defaultPostExitGrace
}

func isTerminalJobStatus(status string) bool {
	switch status {
	case "completed", "errored", "canceled":
		return true
	default:
		return false
	}
}

func isActiveJobStatus(status string) bool {
	return status == "running" || status == "starting"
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
	f, err := os.CreateTemp(dir, "status.json.*.tmp")
	if err != nil {
		return err
	}
	tmpPath := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Chmod(0o644); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, s.statusFile(st.JobID)); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func buildLaunchEnv(jobID string, req JobLaunchPayload) []string {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	enforceCUDA := mode != "direct" && mode != "unrestricted"
	raw := os.Environ()
	env := make([]string, 0, len(raw)+len(req.Env)+2)
	for _, kv := range raw {
		if strings.HasPrefix(kv, "ARK_GPU_JOB_ID=") {
			continue
		}
		if enforceCUDA && strings.HasPrefix(kv, "CUDA_VISIBLE_DEVICES=") {
			continue
		}
		env = append(env, kv)
	}
	keys := make([]string, 0, len(req.Env))
	for k := range req.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if k == "" || k == "ARK_GPU_JOB_ID" || (enforceCUDA && k == "CUDA_VISIBLE_DEVICES") {
			continue
		}
		env = append(env, k+"="+req.Env[k])
	}
	env = append(env, "ARK_GPU_JOB_ID="+jobID)
	if enforceCUDA {
		if len(req.GPUIndices) > 0 {
			parts := make([]string, len(req.GPUIndices))
			for i, idx := range req.GPUIndices {
				parts[i] = strconv.Itoa(idx)
			}
			env = append(env, "CUDA_VISIBLE_DEVICES="+strings.Join(parts, ","))
		} else {
			env = append(env, "CUDA_VISIBLE_DEVICES=")
		}
	}
	return env
}

func (s *ComputeSupervisor) existingRunningJobLocked(jobID string) (JobLaunchedPayload, bool) {
	st, ok := s.readStatus(jobID)
	if !ok || st.Status != "running" {
		return JobLaunchedPayload{}, false
	}
	pgid := st.PGID
	if pgid <= 0 {
		pgid = st.PID
	}
	if !jobProcessGroupAlive(pgid, jobID) && !processAliveForJob(st.PID, jobID) {
		return JobLaunchedPayload{}, false
	}
	return JobLaunchedPayload{
		JobID:     jobID,
		Status:    "running",
		PID:       st.PID,
		PGID:      pgid,
		LogPath:   st.LogPath,
		StartedAt: st.StartedAt,
	}, true
}

func waitForPGIDExit(pgid int, budget time.Duration) bool {
	if !processGroupAlive(pgid) {
		return true
	}
	deadline := time.Now().Add(budget)
	for time.Now().Before(deadline) {
		time.Sleep(pgidPollInterval)
		if !processGroupAlive(pgid) {
			return true
		}
	}
	return !processGroupAlive(pgid)
}

func (s *ComputeSupervisor) sweepProcessGroup(pgid int, jobID string, grace time.Duration) error {
	if pgid <= 0 || !jobProcessGroupAlive(pgid, jobID) {
		return nil
	}
	_ = terminateProcessGroup(pgid)
	if waitForPGIDExit(pgid, grace) {
		return nil
	}
	_ = killProcessGroup(pgid)
	if waitForPGIDExit(pgid, sigkillWaitBudget) {
		return nil
	}
	return fmt.Errorf("process group %d for job %s still alive after SIGKILL", pgid, jobID)
}

func (s *ComputeSupervisor) waitManagedJob(cmd *exec.Cmd, logFile *os.File, st ManagedJobState, timeoutMin int, waiter *jobWaiter) {
	finishedWaiter := false
	markWaiterDone := func() {
		if !finishedWaiter {
			finishedWaiter = true
			s.finishJobWaiter(st.JobID, waiter)
		}
	}
	defer markWaiterDone()
	pgid := st.PGID
	if pgid <= 0 {
		pgid = st.PID
	}

	var timerMu sync.Mutex
	var exited bool
	var termTimer *time.Timer
	var killTimer *time.Timer
	if timeoutMin > 0 {
		termTimer = time.AfterFunc(time.Duration(timeoutMin)*time.Minute, func() {
			timerMu.Lock()
			if exited {
				timerMu.Unlock()
				return
			}
			if jobProcessGroupAlive(pgid, st.JobID) {
				_ = terminateProcessGroup(pgid)
				killTimer = time.AfterFunc(defaultCancelGrace, func() {
					timerMu.Lock()
					stillRunning := !exited
					timerMu.Unlock()
					if stillRunning && jobProcessGroupAlive(pgid, st.JobID) {
						_ = killProcessGroup(pgid)
					}
				})
			}
			timerMu.Unlock()
		})
	}

	waitErr := cmd.Wait()
	_ = logFile.Close()

	timerMu.Lock()
	exited = true
	if termTimer != nil {
		termTimer.Stop()
	}
	if killTimer != nil {
		killTimer.Stop()
	}
	timerMu.Unlock()

	rc := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			rc = exitErr.ExitCode()
		} else {
			rc = -1
		}
	}
	exitPath := filepath.Join(s.jobDir(st.JobID), "exit_code")
	if raw, err := os.ReadFile(exitPath); err == nil {
		if parsed, perr := strconv.Atoi(strings.TrimSpace(string(raw))); perr == nil {
			rc = parsed
		}
	}

	unlock := s.lockJob(st.JobID)
	final, ok := s.readStatus(st.JobID)
	if ok && final.PID > 0 && final.PID != st.PID {
		unlock()
		markWaiterDone()
		return
	}
	if !ok {
		final = st
	}
	if pgid > 0 && jobProcessGroupAlive(pgid, st.JobID) {
		_ = s.sweepProcessGroup(pgid, st.JobID, s.postExitGraceDuration())
	}
	alreadyFinalized := ok && isTerminalJobStatus(final.Status) && final.ExitCode != nil
	if !alreadyFinalized {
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
		if final.EndedAt == "" {
			final.EndedAt = time.Now().UTC().Format(time.RFC3339)
		}
		final.LogTail = readTailTextCapped(st.LogPath, 40, maxTelemetryLogTailBytes)
		_ = s.writeStatus(final)
	}
	unlock()
	markWaiterDone()

	s.mu.Lock()
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		cb(final)
	}
}

func (s *ComputeSupervisor) readExitCodeFile(jobID string) (int, bool) {
	exitPath := filepath.Join(s.jobDir(jobID), "exit_code")
	raw, err := os.ReadFile(exitPath)
	if err != nil {
		return 0, false
	}
	rc, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		return 0, false
	}
	return rc, true
}

func (s *ComputeSupervisor) finalizeFromExitCodeLocked(st ManagedJobState, pgid int, jobID string, rc int) ManagedJobState {
	if pgid > 0 && jobProcessGroupAlive(pgid, jobID) {
		_ = s.sweepProcessGroup(pgid, jobID, s.postExitGraceDuration())
	}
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
	st.LogTail = readTailTextCapped(st.LogPath, 40, maxTelemetryLogTailBytes)
	_ = s.writeStatus(st)
	return st
}

// Poll returns the live reconciled state of a supervised detached job.
func (s *ComputeSupervisor) Poll(jobID string) ManagedJobState {
	unlock := s.lockJob(jobID)
	st, waitPID := s.pollLocked(jobID)
	unlock()
	if waitPID > 0 {
		s.awaitJobWaiter(jobID, waitPID, 250*time.Millisecond)
	}
	return st
}

func (s *ComputeSupervisor) pollLocked(jobID string) (ManagedJobState, int) {
	st, ok := s.readStatus(jobID)
	if !ok {
		return ManagedJobState{JobID: jobID, Status: "unknown", Error: "job not found on worker"}, 0
	}
	if st.Status == "running" {
		pgid := st.PGID
		if pgid <= 0 {
			pgid = st.PID
		}
		// Check exit_code file written by wrapper.sh first (handles post-restart reconciliation).
		if rc, hasExit := s.readExitCodeFile(jobID); hasExit {
			return s.finalizeFromExitCodeLocked(st, pgid, jobID, rc), st.PID
		}
		if (pgid > 0 || st.PID > 0) && !jobProcessGroupAlive(pgid, jobID) && !processAliveForJob(st.PID, jobID) {
			// Re-check exit_code after confirming process death to close the TOCTOU window
			// where wrapper.sh writes exit_code and exits while /proc is being scanned.
			if rc, hasExit := s.readExitCodeFile(jobID); hasExit {
				return s.finalizeFromExitCodeLocked(st, pgid, jobID, rc), st.PID
			}
			st.Status = "errored"
			if st.Error == "" {
				st.Error = "process exited without status"
			}
			if st.EndedAt == "" {
				st.EndedAt = time.Now().UTC().Format(time.RFC3339)
			}
			st.LogTail = readTailTextCapped(st.LogPath, 40, maxTelemetryLogTailBytes)
			_ = s.writeStatus(st)
			return st, st.PID
		}
	}
	st.LogTail = readTailTextCapped(st.LogPath, 40, maxTelemetryLogTailBytes)
	if isTerminalJobStatus(st.Status) {
		return st, st.PID
	}
	return st, 0
}

// Cancel terminates a detached job's entire process group (SIGTERM -> grace -> SIGKILL).
func (s *ComputeSupervisor) Cancel(jobID string, graceSec int) error {
	unlock := s.lockJob(jobID)

	st, ok := s.readStatus(jobID)
	if !ok {
		unlock()
		return nil
	}
	pgid := st.PGID
	if pgid <= 0 {
		pgid = st.PID
	}
	pgidLive := pgid > 0 && jobProcessGroupAlive(pgid, jobID)
	pidLive := st.PID > 0 && st.PID != pgid && processAliveForJob(st.PID, jobID)

	if isTerminalJobStatus(st.Status) && !pgidLive && !pidLive {
		unlock()
		s.awaitJobWaiter(jobID, st.PID, 500*time.Millisecond)
		return nil
	}

	if pgidLive {
		if err := s.sweepProcessGroup(pgid, jobID, s.cancelGraceDuration(graceSec)); err != nil {
			unlock()
			return err
		}
	} else if pidLive {
		if err := s.sweepProcessGroup(st.PID, jobID, s.cancelGraceDuration(graceSec)); err != nil {
			unlock()
			return err
		}
	}

	st.Status = "canceled"
	if st.EndedAt == "" {
		st.EndedAt = time.Now().UTC().Format(time.RFC3339)
	}
	st.LogTail = readTailTextCapped(st.LogPath, 40, maxTelemetryLogTailBytes)
	_ = s.writeStatus(st)
	unlock()
	s.awaitJobWaiter(jobID, st.PID, 500*time.Millisecond)
	return nil
}

// ReconcileJobs scans jobs under stateDir/jobs and returns all active jobs plus
// at most the 32 most recent terminal jobs (sorted by mtime desc) with capped log tails.
func (s *ComputeSupervisor) ReconcileJobs() []ManagedJobState {
	entries, err := os.ReadDir(filepath.Join(s.cfg.StateDir, "jobs"))
	if err != nil {
		return nil
	}
	type terminalEntry struct {
		st    ManagedJobState
		mtime time.Time
	}
	var active []ManagedJobState
	var terminal []terminalEntry
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		st, ok := s.readStatus(name)
		if !ok || st.Status == "unknown" {
			continue
		}
		if isActiveJobStatus(st.Status) {
			reconciled := s.Poll(name)
			if reconciled.Status == "unknown" {
				continue
			}
			if isActiveJobStatus(reconciled.Status) {
				reconciled.LogTail = tailString(reconciled.LogTail, maxTelemetryLogTailBytes)
				active = append(active, reconciled)
				continue
			}
			st = reconciled
		}
		mtime := s.jobMtime(name, e)
		terminal = append(terminal, terminalEntry{st: st, mtime: mtime})
	}
	sort.Slice(active, func(i, j int) bool { return active[i].JobID < active[j].JobID })
	sort.Slice(terminal, func(i, j int) bool {
		if !terminal[i].mtime.Equal(terminal[j].mtime) {
			return terminal[i].mtime.After(terminal[j].mtime)
		}
		return terminal[i].st.JobID < terminal[j].st.JobID
	})
	if len(terminal) > maxReconciledTerminalJobs {
		terminal = terminal[:maxReconciledTerminalJobs]
	}
	out := make([]ManagedJobState, 0, len(active)+len(terminal))
	out = append(out, active...)
	for _, te := range terminal {
		st := te.st
		if st.LogTail == "" && st.LogPath != "" {
			st.LogTail = readTailTextCapped(st.LogPath, 40, maxTelemetryLogTailBytes)
		} else {
			st.LogTail = tailString(st.LogTail, maxTelemetryLogTailBytes)
		}
		out = append(out, st)
	}
	return out
}

func (s *ComputeSupervisor) jobMtime(name string, entry os.DirEntry) time.Time {
	if fi, err := os.Stat(s.statusFile(name)); err == nil {
		return fi.ModTime()
	}
	if fi, err := entry.Info(); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

func readTailTextCapped(path string, maxLines, maxBytes int) string {
	text := readTailText(path, maxLines)
	if maxBytes > 0 {
		return tailString(text, maxBytes)
	}
	return text
}
