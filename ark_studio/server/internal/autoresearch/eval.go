// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package autoresearch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"arkstudio/go/internal/store"
)

const (
	defaultEvalTimeoutSec     = 60
	maxEvalTimeoutSec         = 600
	defaultEvalMaxOutputBytes = 256 * 1024
	maxEvalMaxOutputBytes     = 4 * 1024 * 1024
	maxSnapshotFiles          = 500
	maxSnapshotFileBytes      = 16 * 1024 * 1024
)

// EvalResult captures the outcome of a server-side read-only eval execution.
type EvalResult struct {
	Verified          bool     `json:"verified"`
	Command           string   `json:"command"`
	Cwd               string   `json:"cwd"`
	Score             float64  `json:"score"`
	Cost              *float64 `json:"cost,omitempty"`
	Metric            string   `json:"metric,omitempty"`
	AgentClaimedScore *float64 `json:"agent_claimed_score,omitempty"`
	DurationMS        int64    `json:"duration_ms"`
	StdoutTruncated   bool     `json:"stdout_truncated,omitempty"`
	StderrTruncated   bool     `json:"stderr_truncated,omitempty"`
}

// EvalFailedError is returned when server-side evaluation fails to execute,
// times out, or emits no valid ark-metrics score.
type EvalFailedError struct {
	Code       string `json:"code"`
	Message    string `json:"error"`
	StdoutTail string `json:"stdout_tail,omitempty"`
	StderrTail string `json:"stderr_tail,omitempty"`
	TimedOut   bool   `json:"timed_out,omitempty"`
}

func (e *EvalFailedError) Error() string {
	return e.Message
}

type limitedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rem := b.limit - b.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			b.buf.Write(p)
		} else {
			b.buf.Write(p[:rem])
			b.truncated = true
		}
	} else if len(p) > 0 {
		b.truncated = true
	}
	// Discard excess bytes rather than triggering unexpected SIGPIPE on child.
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *limitedBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

func tailText(s string, maxChars int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxChars {
		return s
	}
	return s[len(s)-maxChars:]
}

// ParseSafeCommand splits cmd into argv without invoking a shell and rejects
// shell metacharacters, command substitution, redirections, or inline shell -c.
func ParseSafeCommand(cmd string) ([]string, error) {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return nil, errors.New("eval_command is empty")
	}
	if strings.ContainsAny(cmd, "\x00\n\r") {
		return nil, errors.New("eval_command must not contain newlines or NUL bytes")
	}

	var args []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	tokenStarted := false

	for i := 0; i < len(cmd); i++ {
		ch := cmd[i]
		if inSingle {
			if ch == '\'' {
				inSingle = false
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		if inDouble {
			switch ch {
			case '"':
				inDouble = false
			case '`':
				return nil, errors.New("eval_command must not contain backtick command substitution")
			case '$':
				if i+1 < len(cmd) && cmd[i+1] == '(' {
					return nil, errors.New("eval_command must not contain $(...) command substitution")
				}
				cur.WriteByte(ch)
			case '\\':
				if i+1 >= len(cmd) {
					return nil, errors.New("eval_command has trailing escape")
				}
				i++
				cur.WriteByte(cmd[i])
			default:
				cur.WriteByte(ch)
			}
			continue
		}
		// Outside quotes: strictly reject shell operators / substitution.
		switch ch {
		case ';', '|', '&', '>', '<', '`':
			return nil, fmt.Errorf("eval_command contains disallowed shell operator %q", string(ch))
		case '$':
			return nil, errors.New("eval_command must not expand shell variables or command substitutions")
		case '\'':
			inSingle = true
			tokenStarted = true
		case '"':
			inDouble = true
			tokenStarted = true
		case '\\':
			if i+1 >= len(cmd) {
				return nil, errors.New("eval_command has trailing escape")
			}
			i++
			cur.WriteByte(cmd[i])
			tokenStarted = true
		default:
			if unicode.IsSpace(rune(ch)) {
				if tokenStarted {
					args = append(args, cur.String())
					cur.Reset()
					tokenStarted = false
				}
			} else {
				cur.WriteByte(ch)
				tokenStarted = true
			}
		}
	}
	if inSingle || inDouble {
		return nil, errors.New("eval_command has unclosed quote")
	}
	if tokenStarted {
		args = append(args, cur.String())
	}
	if len(args) == 0 {
		return nil, errors.New("eval_command has no executable")
	}
	// Block inline shell execution flags (e.g. `bash -c '...'`, `sh -lc '...'`).
	base := strings.ToLower(filepath.Base(args[0]))
	switch base {
	case "sh", "bash", "zsh", "dash", "ash", "fish", "ksh":
		for _, a := range args[1:] {
			if a == "-c" || (strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsRune(a[1:], 'c')) {
				return nil, fmt.Errorf("eval_command disallows inline shell flag %q with %s", a, base)
			}
		}
	}
	return args, nil
}

// ValidateEvalCwdRel ensures a configured eval_cwd is a relative path without
// escaping '..' segments.
func ValidateEvalCwdRel(evalCwd string) error {
	s := strings.TrimSpace(evalCwd)
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\\", "/")
	if strings.HasPrefix(s, "/") || (len(s) >= 2 && s[1] == ':') {
		return fmt.Errorf("eval_cwd must be relative to project/worktree root: %q", evalCwd)
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == ".." {
			return fmt.Errorf("eval_cwd must not escape root with '..': %q", evalCwd)
		}
	}
	return nil
}

// ResolveEvalCwd confines evalCwd inside rootDir after resolving symlinks.
func ResolveEvalCwd(rootDir, evalCwd string) (string, error) {
	if strings.TrimSpace(rootDir) == "" {
		return "", errors.New("eval root directory is empty")
	}
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return "", err
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", fmt.Errorf("eval root directory invalid: %w", err)
	}
	if strings.TrimSpace(evalCwd) == "" {
		return realRoot, nil
	}
	if err := ValidateEvalCwdRel(evalCwd); err != nil {
		return "", err
	}
	target := filepath.Join(realRoot, filepath.FromSlash(strings.ReplaceAll(strings.TrimSpace(evalCwd), "\\", "/")))
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", fmt.Errorf("eval_cwd invalid: %w", err)
	}
	rel, err := filepath.Rel(realRoot, realTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("eval_cwd escapes root directory: %q", evalCwd)
	}
	info, err := os.Stat(realTarget)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("eval_cwd is not a directory: %q", evalCwd)
	}
	return realTarget, nil
}

func safeEvalEnv() []string {
	allow := map[string]bool{
		"PATH": true, "HOME": true, "TMPDIR": true, "LANG": true, "LC_ALL": true,
		"PYTHONPATH": true, "VIRTUAL_ENV": true, "CONDA_PREFIX": true,
		"GOPATH": true, "GOCACHE": true, "GOMODCACHE": true, "CGO_ENABLED": true,
	}
	var out []string
	for _, kv := range os.Environ() {
		idx := strings.IndexByte(kv, '=')
		if idx <= 0 {
			continue
		}
		if allow[kv[:idx]] {
			out = append(out, kv)
		}
	}
	return out
}

func snapshotReadonly(rootDir string, readonlyPaths []string) map[string]string {
	snap := map[string]string{}
	count := 0
	for _, raw := range readonlyPaths {
		rel := cleanRelPath(raw)
		if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains("/"+rel+"/", "/../") {
			continue
		}
		full := filepath.Join(rootDir, filepath.FromSlash(rel))
		info, err := os.Stat(full)
		if err != nil {
			snap[rel] = "missing"
			continue
		}
		if !info.IsDir() {
			snap[rel] = fileDigest(full, info)
			count++
			continue
		}
		_ = filepath.WalkDir(full, func(path string, d fs.DirEntry, wErr error) error {
			if wErr != nil || count >= maxSnapshotFiles {
				return filepath.SkipAll
			}
			if d.IsDir() {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			subRel, err := filepath.Rel(rootDir, path)
			if err != nil {
				return nil
			}
			snap[filepath.ToSlash(subRel)] = fileDigest(path, fi)
			count++
			return nil
		})
	}
	return snap
}

func fileDigest(path string, info os.FileInfo) string {
	meta := fmt.Sprintf("size=%d:mtime=%d", info.Size(), info.ModTime().UnixNano())
	if info.Size() > maxSnapshotFileBytes {
		return meta
	}
	f, err := os.Open(path)
	if err != nil {
		return meta + ":unreadable"
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(f, maxSnapshotFileBytes+1)); err != nil {
		return meta + ":err"
	}
	return meta + ":sha256=" + hex.EncodeToString(h.Sum(nil))
}

func diffSnapshots(before, after map[string]string) string {
	keys := map[string]struct{}{}
	for k := range before {
		keys[k] = struct{}{}
	}
	for k := range after {
		keys[k] = struct{}{}
	}
	var sorted []string
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	var changed []string
	for _, k := range sorted {
		if before[k] != after[k] {
			changed = append(changed, k)
		}
	}
	return strings.Join(changed, ", ")
}

func gitStatusPorcelain(ctx context.Context, rootDir string) (string, bool) {
	if !fileExists(filepath.Join(rootDir, ".git")) {
		return "", false
	}
	gctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(gctx, "git", "status", "--porcelain", "--untracked-files=normal")
	cmd.Dir = rootDir
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	return string(out), true
}

func parseEvalMetrics(stdout, expectedMetric string) (float64, *float64, error) {
	// 1. Prefer fenced ```ark-metrics blocks using the canonical store parser.
	entries, parseErrs := store.ParseArkMetrics(stdout)
	if len(entries) > 0 {
		var chosen *store.ArkMetricEntry
		for i := len(entries) - 1; i >= 0; i-- {
			e := &entries[i]
			if e.Score == nil {
				continue
			}
			if expectedMetric != "" && e.Metric != "" && !strings.EqualFold(e.Metric, expectedMetric) {
				continue
			}
			chosen = e
			break
		}
		if chosen == nil {
			return 0, nil, fmt.Errorf("ark-metrics output did not include a valid score for metric %q", expectedMetric)
		}
		return *chosen.Score, chosen.Cost, nil
	}
	if len(parseErrs) > 0 {
		return 0, nil, fmt.Errorf("invalid ark-metrics block in eval output: %s", strings.Join(parseErrs, "; "))
	}

	// 2. Fallback: raw JSON object (either entire stdout or last JSON line).
	trimmed := strings.TrimSpace(stdout)
	candidates := []string{trimmed}
	if lines := strings.Split(trimmed, "\n"); len(lines) > 1 {
		for i := len(lines) - 1; i >= 0; i-- {
			l := strings.TrimSpace(lines[i])
			if strings.HasPrefix(l, "{") && strings.HasSuffix(l, "}") {
				candidates = append(candidates, l)
				break
			}
		}
	}
	for _, raw := range candidates {
		if !strings.HasPrefix(raw, "{") || !strings.HasSuffix(raw, "}") {
			continue
		}
		var obj struct {
			Metric string   `json:"metric"`
			Score  *float64 `json:"score"`
			Cost   *float64 `json:"cost"`
		}
		if err := json.Unmarshal([]byte(raw), &obj); err != nil {
			continue
		}
		if obj.Score == nil || math.IsNaN(*obj.Score) || math.IsInf(*obj.Score, 0) {
			continue
		}
		if expectedMetric != "" && obj.Metric != "" && !strings.EqualFold(strings.TrimSpace(obj.Metric), expectedMetric) {
			return 0, nil, fmt.Errorf("eval metric mismatch: got %q, expected %q", obj.Metric, expectedMetric)
		}
		var cost *float64
		if obj.Cost != nil && !math.IsNaN(*obj.Cost) && !math.IsInf(*obj.Cost, 0) {
			c := *obj.Cost
			cost = &c
		}
		return *obj.Score, cost, nil
	}
	return 0, nil, errors.New("eval output did not contain a valid ark-metrics block or JSON score")
}

// RunServerEval executes cfg.EvalCommand directly via exec.CommandContext (no
// shell), enforces cwd confinement, bounded timeout and output buffers, checks
// that readonly paths and git workspace state were not mutated, and parses the
// authoritative metric score from stdout.
func RunServerEval(ctx context.Context, rootDir string, cfg RunConfig) (*EvalResult, bool, error) {
	norm := cfg.Normalize()
	argv, err := ParseSafeCommand(norm.EvalCommand)
	if err != nil {
		return nil, false, &EvalFailedError{Code: "EVAL_INVALID_COMMAND", Message: err.Error()}
	}
	cwd, err := ResolveEvalCwd(rootDir, norm.EvalCwd)
	if err != nil {
		return nil, false, &EvalFailedError{Code: "EVAL_INVALID_CWD", Message: err.Error()}
	}

	roBefore := snapshotReadonly(rootDir, norm.ReadonlyPaths)
	gitBefore, hasGit := gitStatusPorcelain(ctx, rootDir)

	timeout := time.Duration(norm.EvalTimeoutSec) * time.Second
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	stdout := &limitedBuffer{limit: norm.EvalMaxOutputBytes}
	stderr := &limitedBuffer{limit: norm.EvalMaxOutputBytes}
	cmd := exec.CommandContext(tctx, argv[0], argv[1:]...)
	cmd.Dir = cwd
	cmd.Env = safeEvalEnv()
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	start := time.Now()
	runErr := cmd.Run()
	dur := time.Since(start)

	// Always verify workspace read-only integrity even if command failed.
	roAfter := snapshotReadonly(rootDir, norm.ReadonlyPaths)
	if changed := diffSnapshots(roBefore, roAfter); changed != "" {
		return nil, true, fmt.Errorf("eval command mutated readonly path(s): %s", changed)
	}
	if hasGit {
		if gitAfter, ok := gitStatusPorcelain(ctx, rootDir); ok && gitAfter != gitBefore {
			return nil, true, errors.New("eval command mutated workspace git status")
		}
	}

	if errors.Is(tctx.Err(), context.DeadlineExceeded) {
		return nil, false, &EvalFailedError{
			Code:       "EVAL_TIMEOUT",
			Message:    fmt.Sprintf("eval command timed out after %ds", norm.EvalTimeoutSec),
			StdoutTail: tailText(stdout.String(), 512),
			StderrTail: tailText(stderr.String(), 512),
			TimedOut:   true,
		}
	}
	if runErr != nil {
		return nil, false, &EvalFailedError{
			Code:       "EVAL_EXIT_NONZERO",
			Message:    fmt.Sprintf("eval command failed: %v", runErr),
			StdoutTail: tailText(stdout.String(), 512),
			StderrTail: tailText(stderr.String(), 512),
		}
	}
	if stdout.Truncated() {
		return nil, false, &EvalFailedError{
			Code:       "EVAL_OUTPUT_TRUNCATED",
			Message:    fmt.Sprintf("eval stdout exceeded max_output_bytes (%d)", norm.EvalMaxOutputBytes),
			StdoutTail: tailText(stdout.String(), 512),
			StderrTail: tailText(stderr.String(), 512),
		}
	}

	score, cost, err := parseEvalMetrics(stdout.String(), norm.Metric)
	if err != nil {
		return nil, false, &EvalFailedError{
			Code:       "EVAL_METRICS_INVALID",
			Message:    err.Error(),
			StdoutTail: tailText(stdout.String(), 512),
			StderrTail: tailText(stderr.String(), 512),
		}
	}
	return &EvalResult{
		Verified:        true,
		Command:         norm.EvalCommand,
		Cwd:             cwd,
		Score:           score,
		Cost:            cost,
		Metric:          norm.Metric,
		DurationMS:      dur.Milliseconds(),
		StdoutTruncated: stdout.Truncated(),
		StderrTruncated: stderr.Truncated(),
	}, false, nil
}
