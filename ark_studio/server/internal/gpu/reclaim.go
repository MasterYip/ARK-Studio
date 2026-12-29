// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// reclaim.go implements remote GPU job transient systemd user scope launching,
// full scope/tree process reclamation (SIGTERM -> bounded wait -> cgroup.kill /
// systemctl kill -> confirm empty, with pkill -s / -$p / env-scan fallback),
// safe /dev/shm cleanup, and bounded parallel reap workers (T-0722 A4, B1, E).

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

const (
	gpuJobsSliceName = "ark-gpu-jobs.slice"
	maxParallelReap  = 16
)

// reclaimGraceDecisec is the SIGTERM -> SIGKILL wait in 0.1s units for
// post-exit (DONE/LOST) orphan descendant cleanup (default 30 = 3.0s).
var reclaimGraceDecisec = 30

// safeJobUnitID normalizes a job ID into a systemd-safe & path-safe token.
func safeJobUnitID(jobID string) string {
	var b strings.Builder
	for i := 0; i < len(jobID) && b.Len() < 60; i++ {
		c := jobID[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "job"
	}
	return b.String()
}

// jobScopeUnitName returns the transient systemd unit base name (without .scope).
func jobScopeUnitName(jobID string) string {
	return "ark-gpu-job-" + safeJobUnitID(jobID)
}

// jobShmDirShellExpr returns the remote shell expression for per-job /dev/shm dir.
func jobShmDirShellExpr(jobID string) string {
	return "/dev/shm/ark-gpu-$(id -u)-" + safeJobUnitID(jobID)
}

// buildScopedLaunchCommand constructs the remote launch shell command that
// starts a job inside `systemd-run --user --scope --collect --quiet
// --slice=ark-gpu-jobs.slice --unit=ark-gpu-job-<safe-id>` when user systemd
// is available, falling back cleanly to `setsid -f bash <launch.sh>`, while
// recording scope, cgroup, started_epoch, and exporting per-job ARK_SHM_DIR.
func buildScopedLaunchCommand(state, jobID, body string) string {
	unitName := jobScopeUnitName(jobID)
	scopeName := unitName + ".scope"
	shmExpr := jobShmDirShellExpr(jobID)

	logPath := state + "/job.log"
	pidPath := state + "/pid"
	launchPath := state + "/launch.sh"
	lockPath := state + "/launch.lock"
	statusPath := state + "/status"
	scopePath := state + "/scope"
	cgroupPath := state + "/cgroup"
	startedPath := state + "/started_epoch"
	shmPath := state + "/shm_dir"

	qs := ShlexQuote(state)
	qPid := ShlexQuote(pidPath)
	qLock := ShlexQuote(lockPath)
	qLaunch := ShlexQuote(launchPath)
	qLog := ShlexQuote(logPath)
	qScope := ShlexQuote(scopePath)
	qCgroup := ShlexQuote(cgroupPath)
	qStarted := ShlexQuote(startedPath)
	qShm := ShlexQuote(shmPath)
	qUnit := ShlexQuote(unitName)
	qScopeName := ShlexQuote(scopeName)
	qJobID := ShlexQuote(jobID)
	qNeedle := ShlexQuote("ARK_GPU_JOB_ID=" + jobID)

	launcher := "#!/usr/bin/env bash\n" +
		"export ARK_GPU_JOB_ID=" + qJobID + "\n" +
		`export ARK_SHM_DIR="` + shmExpr + `"` + "\n" +
		`mkdir -p "$ARK_SHM_DIR" 2>/dev/null || true` + "\n" +
		`printf '%s\n' "$ARK_SHM_DIR" > ` + qShm + "\n" +
		"date +%s > " + qStarted + "\n" +
		"if [ -r /proc/self/cgroup ]; then\n" +
		`  cg_rel=$(awk -F: '$1=="0"{print $3}' /proc/self/cgroup 2>/dev/null | head -1)` + "\n" +
		`  if [ -n "$cg_rel" ] && [ -d "/sys/fs/cgroup${cg_rel}" ]; then` + "\n" +
		`    printf '%s\n' "/sys/fs/cgroup${cg_rel}" > ` + qCgroup + "\n" +
		`    case "$cg_rel" in */` + scopeName + `) printf '%s\n' ` + qScopeName + ` > ` + qScope + ` ;; esac` + "\n" +
		"  fi\n" +
		"fi\n" +
		"tmp=" + qPid + ".tmp.$$\n" +
		`echo $$ > "$tmp" && mv -f "$tmp" ` + qPid + "\n" +
		"exec bash " + qs + "/job.sh\n"

	dbusProbe := `if [ -z "${XDG_RUNTIME_DIR:-}" ] && [ -S "/run/user/$(id -u)/bus" ]; then export XDG_RUNTIME_DIR="/run/user/$(id -u)"; fi; ` +
		`if [ -z "${DBUS_SESSION_BUS_ADDRESS:-}" ] && [ -n "${XDG_RUNTIME_DIR:-}" ] && [ -S "${XDG_RUNTIME_DIR}/bus" ]; then export DBUS_SESSION_BUS_ADDRESS="unix:path=${XDG_RUNTIME_DIR}/bus"; fi; `

	return "mkdir -p " + qs + " && ( " +
		"if command -v flock >/dev/null 2>&1; then exec 9>" + qLock + "; flock -w 10 9 || exit 73; fi; " +
		"if [ -s " + qPid + " ]; then existing=$(cat " + qPid + " 2>/dev/null | tr -dc '0-9'); " +
		`if [ -n "$existing" ] && kill -0 "$existing" 2>/dev/null; then ` +
		`if [ ! -r "/proc/$existing/environ" ] || tr '\0' '\n' < "/proc/$existing/environ" 2>/dev/null | grep -Fqx ` + qNeedle + `; then ` +
		`echo "__ARK_PID__:$existing"; exit 0; fi; fi; fi; ` +
		"rm -f " + qPid + " " + ShlexQuote(statusPath) + " " + qScope + " " + qCgroup + " " + qStarted + " " + qShm + " && " +
		"date +%s > " + qStarted + " && " +
		"printf '%s' " + ShlexQuote(body) + " > " + qs + "/job.sh && " +
		"printf '%s' " + ShlexQuote(launcher) + " > " + qLaunch + " && " +
		"chmod +x " + qs + "/job.sh " + qLaunch + " && " +
		"_use_scope=0; " +
		dbusProbe +
		"if command -v systemd-run >/dev/null 2>&1 && systemctl --user show-environment >/dev/null 2>&1; then " +
		"systemctl --user reset-failed " + qScopeName + " 2>/dev/null || true; _use_scope=1; fi; " +
		`if [ "$_use_scope" = "1" ]; then ` +
		"ARK_GPU_JOB_ID=" + qJobID + " setsid -f systemd-run --user --scope --collect --quiet --slice=" + gpuJobsSliceName + " --unit=" + qUnit + " -- bash " + qLaunch + " </dev/null > " + qLog + " 2>&1 9>&-; " +
		"for i in $(seq 1 25); do [ -s " + qPid + " ] && break; sleep 0.1; done; fi; " +
		"if [ ! -s " + qPid + " ]; then " +
		"ARK_GPU_JOB_ID=" + qJobID + " setsid -f bash " + qLaunch + " </dev/null > " + qLog + " 2>&1 9>&-; " +
		"for i in $(seq 1 50); do [ -s " + qPid + " ] && break; sleep 0.1; done; fi; " +
		"pid=$(cat " + qPid + " 2>/dev/null | tr -dc '0-9'); " +
		`if [ -n "$pid" ]; then echo "__ARK_PID__:$pid"; fi )`
}

// reclaimShellCommand builds the remote shell script that reclaims an entire
// GPU job scope/process tree (SIGTERM -> bounded wait -> cgroup.kill /
// systemctl --user kill -s KILL -> confirm empty cgroup.procs, with pkill -s,
// -$p, and ARK_GPU_JOB_ID env-scan fallbacks) and safely cleans $ARK_SHM_DIR
// plus unreferenced user-owned /dev/shm files created since started_epoch.
func reclaimShellCommand(pid int64, stateDir, jobID string, graceDecisec int) string {
	if graceDecisec < 1 {
		graceDecisec = 1
	}
	pidPath := ""
	if stateDir != "" {
		pidPath = stateDir + "/pid"
	}
	if pid <= 0 && pidPath == "" && jobID == "" {
		return `echo "__ARK_KILLED__"`
	}

	var b strings.Builder
	b.WriteString(`if [ -z "${XDG_RUNTIME_DIR:-}" ] && [ -S "/run/user/$(id -u)/bus" ]; then export XDG_RUNTIME_DIR="/run/user/$(id -u)"; fi; `)
	b.WriteString(`if [ -z "${DBUS_SESSION_BUS_ADDRESS:-}" ] && [ -n "${XDG_RUNTIME_DIR:-}" ] && [ -S "${XDG_RUNTIME_DIR}/bus" ]; then export DBUS_SESSION_BUS_ADDRESS="unix:path=${XDG_RUNTIME_DIR}/bus"; fi; `)

	if pid > 0 {
		b.WriteString("p=" + strconv.FormatInt(pid, 10) + "; ")
	} else if pidPath != "" {
		b.WriteString("p=$(cat " + ShlexQuote(pidPath) + " 2>/dev/null | tr -dc '0-9'); ")
	} else {
		b.WriteString(`p=""; `)
	}
	b.WriteString(`[ "$p" = "0" ] && p=""; `)

	if stateDir != "" {
		qScope := ShlexQuote(stateDir + "/scope")
		qCg := ShlexQuote(stateDir + "/cgroup")
		qStarted := ShlexQuote(stateDir + "/started_epoch")
		qShm := ShlexQuote(stateDir + "/shm_dir")
		b.WriteString("scope=$(cat " + qScope + " 2>/dev/null | tr -d '\\r\\n'); ")
		b.WriteString(`case "$scope" in ark-gpu-job-*.scope) ;; *) scope="" ;; esac; `)
		b.WriteString("cg=$(cat " + qCg + " 2>/dev/null | tr -d '\\r\\n'); ")
		b.WriteString(`case "$cg" in /sys/fs/cgroup/*/ark-gpu-job-*) case "$cg" in *..*) cg="" ;; esac ;; *) cg="" ;; esac; `)
		b.WriteString("started_epoch=$(cat " + qStarted + " 2>/dev/null | tr -dc '0-9'); ")
		b.WriteString("shm_dir=$(cat " + qShm + " 2>/dev/null | tr -d '\\r\\n'); ")
	} else {
		b.WriteString(`scope=""; cg=""; started_epoch=""; shm_dir=""; `)
	}

	if jobID != "" {
		b.WriteString(`if [ -z "$shm_dir" ]; then shm_dir="` + jobShmDirShellExpr(jobID) + `"; fi; `)
		b.WriteString(`case "$shm_dir" in /dev/shm/ark-gpu-*) case "$shm_dir" in *..*) shm_dir="" ;; esac ;; *) shm_dir="" ;; esac; `)
		qNeedle := ShlexQuote("ARK_GPU_JOB_ID=" + jobID)
		b.WriteString(`if [ -n "$p" ] && [ -r "/proc/$p/environ" ] && tr '\0' '\n' < "/proc/$p/environ" 2>/dev/null | grep -Fq "ARK_GPU_JOB_ID=" && ! tr '\0' '\n' < "/proc/$p/environ" 2>/dev/null | grep -Fqx ` + qNeedle + `; then p=""; fi; `)
		b.WriteString(`_uid=$(id -u); `)
		b.WriteString(`_env_pids() { for d in /proc/[0-9]*; do ep=${d#/proc/}; [ "$ep" = "$$" ] || [ "$ep" = "$PPID" ] && continue; [ -r "$d/environ" ] || continue; euid=$(stat -c '%u' "$d" 2>/dev/null) || continue; [ "$euid" = "$_uid" ] || continue; if tr '\0' '\n' < "$d/environ" 2>/dev/null | grep -Fqx ` + qNeedle + `; then echo "$ep"; fi; done; }; `)
	} else {
		b.WriteString(`shm_dir=""; _env_pids() { :; }; `)
	}

	// A group (or pid) whose remaining members are all zombies is dead: they
	// wait for a parent to reap them, e.g. a subreaper that does not (T-0736).
	b.WriteString(reclaimLiveHelpers)
	b.WriteString(`_alive() { ` +
		`if [ -n "$cg" ] && [ -f "$cg/cgroup.procs" ]; then grep -q '[0-9]' "$cg/cgroup.procs" 2>/dev/null && return 0; ` +
		`elif [ -n "$scope" ] && command -v systemctl >/dev/null 2>&1 && systemctl --user is-active --quiet "$scope" 2>/dev/null; then return 0; fi; ` +
		`if [ -n "$p" ] && (_pg_live "$p" || _pid_live "$p"); then return 0; fi; ` +
		`[ -n "$(_env_pids)" ] && return 0; ` +
		`return 1; }; `)

	b.WriteString(`if _alive; then ` +
		`if [ -n "$cg" ] && [ -f "$cg/cgroup.procs" ]; then cpids=$(tr '\n' ' ' < "$cg/cgroup.procs" 2>/dev/null); [ -n "$cpids" ] && kill -TERM $cpids 2>/dev/null || true; fi; ` +
		`if [ -n "$scope" ] && command -v systemctl >/dev/null 2>&1; then systemctl --user kill -s TERM "$scope" 2>/dev/null || true; fi; ` +
		`if [ -n "$p" ]; then kill -TERM -"$p" 2>/dev/null || true; kill -TERM "$p" 2>/dev/null || true; command -v pkill >/dev/null 2>&1 && pkill -TERM -s "$p" 2>/dev/null || true; fi; ` +
		`epids=$(_env_pids); [ -n "$epids" ] && kill -TERM $epids 2>/dev/null || true; ` +
		`for i in $(seq 1 ` + strconv.Itoa(graceDecisec) + `); do _alive || break; sleep 0.1; done; ` +
		`if _alive; then ` +
		`if [ -n "$cg" ] && [ -w "$cg/cgroup.kill" ]; then echo 1 > "$cg/cgroup.kill" 2>/dev/null || true; fi; ` +
		`if [ -n "$cg" ] && [ -f "$cg/cgroup.procs" ]; then cpids=$(tr '\n' ' ' < "$cg/cgroup.procs" 2>/dev/null); [ -n "$cpids" ] && kill -KILL $cpids 2>/dev/null || true; fi; ` +
		`if [ -n "$scope" ] && command -v systemctl >/dev/null 2>&1; then systemctl --user kill -s KILL "$scope" 2>/dev/null || true; fi; ` +
		`if [ -n "$p" ]; then kill -KILL -"$p" 2>/dev/null || true; kill -KILL "$p" 2>/dev/null || true; command -v pkill >/dev/null 2>&1 && pkill -KILL -s "$p" 2>/dev/null || true; fi; ` +
		`epids=$(_env_pids); [ -n "$epids" ] && kill -KILL $epids 2>/dev/null || true; ` +
		`for i in $(seq 1 20); do _alive || break; ` +
		`if [ -n "$cg" ] && [ -w "$cg/cgroup.kill" ]; then echo 1 > "$cg/cgroup.kill" 2>/dev/null || true; fi; ` +
		`if [ -n "$cg" ] && [ -f "$cg/cgroup.procs" ]; then cpids=$(tr '\n' ' ' < "$cg/cgroup.procs" 2>/dev/null); [ -n "$cpids" ] && kill -KILL $cpids 2>/dev/null || true; fi; ` +
		`sleep 0.05; done; fi; fi; `)

	b.WriteString(`if _alive; then echo "__ARK_STILL_ALIVE__"; exit 0; fi; `)

	// Safe /dev/shm cleanup after zero surviving processes are confirmed.
	b.WriteString(`if [ -n "$shm_dir" ] && [ -e "$shm_dir" ]; then rm -rf -- "$shm_dir" 2>/dev/null || true; fi; `)
	b.WriteString(`if [ -n "$started_epoch" ] && [ -d /dev/shm ]; then ` +
		`_shm_uid=$(id -u); ` +
		`_open_shm=$(timeout -k 1 -s KILL 2 bash -c '{ readlink /proc/[0-9]*/fd/* 2>/dev/null; awk '\''$6 ~ /^\/dev\/shm\// {print $6}'\'' /proc/[0-9]*/maps 2>/dev/null; } | grep '\''^/dev/shm/'\'' | sort -u' 2>/dev/null || true); ` +
		`for f in /dev/shm/*; do ` +
		`[ -f "$f" ] && [ ! -L "$f" ] || continue; ` +
		`fuid=$(stat -c '%u' "$f" 2>/dev/null) || continue; [ "$fuid" = "$_shm_uid" ] || continue; ` +
		`fmtime=$(stat -c '%Y' "$f" 2>/dev/null) || continue; [ "$fmtime" -ge "$started_epoch" ] || continue; ` +
		`if [ -n "$_open_shm" ] && printf '%s\n' "$_open_shm" | grep -Fqx "$f"; then continue; fi; ` +
		`rm -f -- "$f" 2>/dev/null || true; done; fi; `)

	b.WriteString(`echo "__ARK_KILLED__"`)
	return b.String()
}

// reclaimLiveHelpers defines _pg_live PGID / _pid_live PID: kill -0 succeeds
// and at least one member is not a zombie (ps stat Z).  Without ps the kill -0
// answer stands.
const reclaimLiveHelpers = `_pg_live() { kill -0 -"$1" 2>/dev/null || return 1; command -v ps >/dev/null 2>&1 || return 0; ` +
	`ps -eo pgid=,stat= 2>/dev/null | awk -v g="$1" '$1==g && $2 !~ /^Z/ {f=1} END {exit !f}'; }; ` +
	`_pid_live() { kill -0 "$1" 2>/dev/null || return 1; command -v ps >/dev/null 2>&1 || return 0; ` +
	`ps -o stat= -p "$1" 2>/dev/null | awk '$1 !~ /^Z/ {f=1} END {exit !f}'; }; `

type reclaimableBackend interface {
	Reclaim(ctx context.Context, server, job, cfg *pyjson.Object) error
}

func reclaimBackend(ctx context.Context, b Backend, server, job, cfg *pyjson.Object) {
	if rb, ok := b.(reclaimableBackend); ok {
		_ = rb.Reclaim(ctx, server, job, cfg)
	}
}

func reclaimShellProcess(ctx context.Context, server, job, cfg *pyjson.Object, grace int, run shellRunner) error {
	pid, hasPID := pgidOf(job)
	if !hasPID {
		pid, hasPID = pidOf(job)
	}
	jobID := pyjson.Str(orEmpty(job.Value("id")))
	stateDir := ""
	if cfg != nil && jobID != "" {
		if qObj, ok := cfg.Value("queue").(*pyjson.Object); ok {
			stateDir = ServerStateDir(server, qObj) + "/" + jobID
		}
	}
	if !hasPID && stateDir == "" && jobID == "" {
		return nil
	}
	if grace < 1 {
		grace = killGraceDecisec
	}
	timeout := max(15, grace/10+10)
	res := run(ctx, reclaimShellCommand(pid, stateDir, jobID, grace), timeout)
	if !res.OK() {
		msg := res.Message
		if msg == "" {
			msg = "cancel command failed"
		}
		return errors.New(msg)
	}
	if strings.Contains(res.Stdout, "__ARK_STILL_ALIVE__") {
		return errors.New("remote process group still alive after SIGKILL")
	}
	return nil
}

// ------------------------------------------------ parallel reap workers (E)

func reapPendingCancelsParallel(q *Queue, cfg *pyjson.Object) error {
	rows, err := q.query("SELECT * FROM gpu_jobs WHERE cancel_requested_at IS NOT NULL AND status IN ('canceled','starting','running')")
	if err != nil || len(rows) == 0 {
		return err
	}
	type cancelItem struct {
		row    sqlitedb.Row
		job    *pyjson.Object
		id     string
		server *pyjson.Object
	}
	items := make([]cancelItem, 0, len(rows))
	for _, row := range rows {
		job := public(row)
		id := pyjson.Str(orEmpty(job.Value("id")))
		server := findServer(cfg, job.Value("server"))
		if server == nil {
			_ = q.exec("UPDATE gpu_jobs SET cancel_requested_at=NULL WHERE id=?", id)
			continue
		}
		items = append(items, cancelItem{row: row, job: job, id: id, server: server})
	}
	if len(items) == 0 {
		return nil
	}
	errs := make([]error, len(items))
	slots := make(chan struct{}, min(maxParallelReap, len(items)))
	var wg sync.WaitGroup
	for i, it := range items {
		wg.Add(1)
		go func(i int, it cancelItem) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			errs[i] = q.backendFor(it.server).Cancel(context.Background(), it.server, it.job, cfg)
		}(i, it)
	}
	wg.Wait()
	for i, it := range items {
		if errs[i] != nil {
			continue
		}
		now := clock.UTCNow()
		if it.row.Str("status") != "canceled" {
			_, _ = q.execAffected(
				`UPDATE gpu_jobs SET status='canceled', updated_at=?, ended_at=?, error=?, cancel_requested_at=NULL
				 WHERE id=? AND status IN ('queued','starting','running')`,
				now, now, "canceled by user", it.id)
		} else {
			_ = q.exec("UPDATE gpu_jobs SET cancel_requested_at=NULL WHERE id=?", it.id)
		}
	}
	return nil
}

func reapStartingParallel(q *Queue, cfg *pyjson.Object) error {
	rows, err := q.query("SELECT * FROM gpu_jobs WHERE status='starting' AND external_id=''")
	if err != nil || len(rows) == 0 {
		return err
	}
	type startItem struct {
		row    sqlitedb.Row
		job    *pyjson.Object
		server *pyjson.Object
	}
	type startOutcome struct {
		res PollResult
		err error
	}
	nowTime := clock.Now()
	items := make([]startItem, 0, len(rows))
	for _, row := range rows {
		job := public(row)
		server := findServer(cfg, job.Value("server"))
		staleAfter := serverStartingStaleAfter(server)
		stamp := pyjson.Str(orEmpty(job.Value("updated_at")))
		if stamp == "" {
			stamp = pyjson.Str(orEmpty(job.Value("started_at")))
		}
		if stamp == "" {
			stamp = pyjson.Str(orEmpty(job.Value("created_at")))
		}
		if ts, hasTS := parseISO(stamp); hasTS && nowTime.Sub(ts) < staleAfter {
			continue
		}
		if server == nil {
			now := clock.UTCNow()
			if err := q.exec(`UPDATE gpu_jobs SET status='errored', exit_code=-1, updated_at=?, ended_at=?, error=?
				WHERE id=? AND status='starting'`,
				now, now, "stale starting job: server not configured", job.Value("id")); err != nil {
				return err
			}
			continue
		}
		items = append(items, startItem{row: row, job: job, server: server})
	}
	if len(items) == 0 {
		return nil
	}
	outcomes := make([]startOutcome, len(items))
	slots := make(chan struct{}, min(maxParallelReap, len(items)))
	var wg sync.WaitGroup
	for i, it := range items {
		wg.Add(1)
		go func(i int, it startItem) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			backend := q.backendFor(it.server)
			res, pollErr := backend.Poll(context.Background(), it.server, it.job, cfg)
			if pollErr != nil {
				outcomes[i] = startOutcome{err: pollErr}
				return
			}
			if res.Unknown {
				if it.row.Int("poll_failures")+1 >= unknownPollFailureLimit {
					_ = backend.Cancel(context.Background(), it.server, it.job, cfg)
				}
			} else {
				adoptExtID := strings.TrimSpace(res.ExternalID)
				if !validExternalID(adoptExtID) {
					adoptExtID = ""
				}
				adoptActive := (res.Status == "running" && res.PID > 0) ||
					((res.Status == "running" || res.Status == "queued" || res.Status == "starting") && adoptExtID != "")
				if !adoptActive {
					reclaimBackend(context.Background(), backend, it.server, it.job, cfg)
				}
			}
			outcomes[i] = startOutcome{res: res}
		}(i, it)
	}
	wg.Wait()

	for i, it := range items {
		if outcomes[i].err != nil {
			return outcomes[i].err
		}
		res := outcomes[i].res
		job := it.job
		now := clock.UTCNow()
		if res.Unknown {
			failures := it.row.Int("poll_failures") + 1
			if failures < unknownPollFailureLimit {
				if err := q.exec(`UPDATE gpu_jobs SET poll_failures=? WHERE id=? AND status='starting'`,
					failures, job.Value("id")); err != nil {
					return err
				}
				continue
			}
			msg := strings.TrimSpace(pyjson.Str(orEmpty(job.Value("error"))))
			if msg == "" {
				msg = "stale starting job: launch interrupted"
			}
			if res.Error != "" && !strings.Contains(msg, res.Error) {
				msg += " (" + res.Error + ")"
			}
			if err := q.exec(`UPDATE gpu_jobs SET status='errored', exit_code=-1, poll_failures=?, updated_at=?, ended_at=?, error=?
				WHERE id=? AND status='starting'`,
				failures, now, now, pytext.Prefix(msg, 500), job.Value("id")); err != nil {
				return err
			}
			continue
		}
		adoptExtID := strings.TrimSpace(res.ExternalID)
		if !validExternalID(adoptExtID) {
			adoptExtID = ""
		}
		gpuJSON := gpuIndicesJSON(res.GPUIndices)
		logPath := res.LogPath
		if logPath == "" {
			logPath = pyjson.Str(orEmpty(job.Value("log_path")))
		}
		adoptActive := (res.Status == "running" && res.PID > 0) ||
			((res.Status == "running" || res.Status == "queued" || res.Status == "starting") && adoptExtID != "")
		if adoptActive {
			var pidVal, pgidVal, startedAt, heartbeatAt any
			if res.PID > 0 {
				pidVal = res.PID
				pgidVal = res.PID
			}
			if res.Status == "running" {
				startedAt = now
				heartbeatAt = now
			}
			if err := q.exec(`UPDATE gpu_jobs SET status=?,
				pid=COALESCE(?, pid), pgid=COALESCE(pgid, ?),
				external_id=CASE WHEN ? != '' THEN ? ELSE external_id END,
				external_state=CASE WHEN ? != '' THEN ? ELSE external_state END,
				gpu_indices=CASE WHEN ? != '' THEN ? ELSE gpu_indices END,
				started_at=COALESCE(started_at, ?), last_heartbeat_at=COALESCE(?, last_heartbeat_at),
				poll_failures=0, error='', updated_at=?, log_path=?
				WHERE id=? AND status='starting'`,
				res.Status, pidVal, pgidVal, adoptExtID, adoptExtID,
				res.ExternalState, res.ExternalState, gpuJSON, gpuJSON,
				startedAt, heartbeatAt, now, logPath, job.Value("id")); err != nil {
				return err
			}
			continue
		}
		code := int64(-1)
		if res.ExitCode != nil {
			code = *res.ExitCode
		}
		status := res.Status
		if status != "completed" && status != "canceled" {
			status = "errored"
		}
		errText := res.Error
		if status == "errored" && errText == "" {
			errText = "stale starting job: remote process not found"
		}
		if err := q.exec(`UPDATE gpu_jobs SET status=?, exit_code=?,
			external_id=CASE WHEN ? != '' THEN ? ELSE external_id END,
			external_state=CASE WHEN ? != '' THEN ? ELSE external_state END,
			gpu_indices=CASE WHEN ? != '' THEN ? ELSE gpu_indices END,
			poll_failures=0, updated_at=?, ended_at=?, error=?, log=?, log_path=?
			WHERE id=? AND status='starting'`,
			status, code, adoptExtID, adoptExtID, res.ExternalState, res.ExternalState,
			gpuJSON, gpuJSON, now, now, pytext.Prefix(errText, 500), res.LogTail, logPath, job.Value("id")); err != nil {
			return err
		}
	}
	return nil
}

func reapActiveParallel(q *Queue, cfg *pyjson.Object) error {
	rows, err := q.query("SELECT * FROM gpu_jobs WHERE status='running' OR (external_id != '' AND status IN ('queued','starting','running'))")
	if err != nil || len(rows) == 0 {
		return err
	}
	type reapItem struct {
		row    sqlitedb.Row
		job    *pyjson.Object
		server *pyjson.Object
	}
	type reapOutcome struct {
		res       PollResult
		err       error
		timedOut  bool
		cancelErr error
	}
	items := make([]reapItem, 0, len(rows))
	nowTime := clock.Now()
	for _, row := range rows {
		job := public(row)
		server := findServer(cfg, job.Value("server"))
		if server == nil {
			continue
		}
		if row.Str("execution_mode") == ExecutionModeExternalWatch {
			if pollSec := row.Int("poll_interval_s"); pollSec > 0 {
				if lastStr := strings.TrimSpace(row.Str("last_poll_at")); lastStr != "" {
					if lastAt, ok := parseISO(lastStr); ok && nowTime.Sub(lastAt).Seconds() < float64(pollSec) {
						continue
					}
				}
			}
		}
		extID := pyjson.Str(orEmpty(job.Value("external_id")))
		_, hasPID := pidOf(job)
		if extID == "" && !hasPID {
			continue
		}
		items = append(items, reapItem{row: row, job: job, server: server})
	}
	if len(items) == 0 {
		return nil
	}
	outcomes := make([]reapOutcome, len(items))
	slots := make(chan struct{}, min(maxParallelReap, len(items)))
	var wg sync.WaitGroup
	for i, it := range items {
		wg.Add(1)
		go func(i int, it reapItem) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			backend := q.backendFor(it.server)
			res, pollErr := backend.Poll(context.Background(), it.server, it.job, cfg)
			if pollErr != nil {
				outcomes[i] = reapOutcome{err: pollErr}
				return
			}
			out := reapOutcome{res: res}
			prevStatus := pyjson.Str(orEmpty(it.job.Value("status")))
			if !res.Unknown {
				if res.Status == "running" && prevStatus == "running" {
					if started, ok := parseISO(pyjson.Str(orEmpty(it.job.Value("started_at")))); ok {
						elapsed := clock.Now().Sub(started).Seconds()
						timeout, _ := it.job.Value("timeout_minutes").(int64)
						if timeout > 0 && elapsed > float64(timeout*60) {
							out.timedOut = true
							out.cancelErr = backend.Cancel(context.Background(), it.server, it.job, cfg)
						}
					}
				} else if res.Status != "queued" && res.Status != "starting" && res.Status != "running" {
					// Post-DONE / LOST full scope & /dev/shm reclaim before releasing slot.
					reclaimBackend(context.Background(), backend, it.server, it.job, cfg)
				}
			}
			outcomes[i] = out
		}(i, it)
	}
	wg.Wait()

	for i, it := range items {
		out := outcomes[i]
		if out.err != nil {
			return out.err
		}
		res := out.res
		job := it.job
		now := clock.UTCNow()
		prevStatus := pyjson.Str(orEmpty(job.Value("status")))
		if res.Unknown {
			failures := it.row.Int("poll_failures") + 1
			if prevStatus == "running" && failures >= unknownPollFailureLimit {
				if started, ok := parseISO(pyjson.Str(orEmpty(job.Value("started_at")))); ok {
					elapsed := clock.Now().Sub(started).Seconds()
					timeout, _ := job.Value("timeout_minutes").(int64)
					if timeout > 0 && elapsed > float64(timeout*60) {
						msg := "job timed out while host was unreachable"
						if res.Error != "" {
							msg += " (" + res.Error + ")"
						}
						if err := q.exec(`UPDATE gpu_jobs SET status='errored', exit_code=-1, poll_failures=?,
							updated_at=?, ended_at=?, error=? WHERE id=? AND status IN ('queued','starting','running')`,
							failures, now, now, pytext.Prefix(msg, 500), job.Value("id")); err != nil {
							return err
						}
						continue
					}
				}
			}
			if err := q.exec(`UPDATE gpu_jobs SET poll_failures=?, poll_error=? WHERE id=? AND status IN ('queued','starting','running')`,
				failures, pytext.Prefix(res.Error, 500), job.Value("id")); err != nil {
				return err
			}
			continue
		}
		if res.Status == "queued" || res.Status == "starting" || res.Status == "running" {
			if out.timedOut {
				var cancelReq any
				if out.cancelErr != nil {
					cancelReq = now
				}
				if err := q.exec(`UPDATE gpu_jobs SET status='errored', exit_code=-1, poll_failures=0, updated_at=?, ended_at=?,
					external_state=?, error=?, cancel_requested_at=COALESCE(?, cancel_requested_at),
					callback_token_hash='', last_poll_at=?
					WHERE id=? AND status IN ('queued','starting','running')`,
					now, now, res.ExternalState, "remote process exited with code -1", cancelReq, now, job.Value("id")); err != nil {
					return err
				}
				continue
			}
			prevExtState := pyjson.Str(orEmpty(job.Value("external_state")))
			prevDetail := it.row.Str("status_detail")
			nextDetail := prevDetail
			if res.StatusDetail != "" {
				nextDetail = res.StatusDetail
			}
			needStartedAt := res.Status == "running" && !pyjson.Truthy(job.Value("started_at"))
			gpuJSON := ""
			if len(res.GPUIndices) > 0 && !sameIntSlices(res.GPUIndices, parseGPUIndices(job.Value("gpu_indices"))) {
				gpuJSON = gpuIndicesJSON(res.GPUIndices)
			}
			rules := parseNotifyRules(it.row.Str("notify_on_json"))
			sent := parseNotifiedEvents(it.row.Str("notified_events_json"))
			var elapsedS int64
			if createdAt, ok := parseISO(it.row.Str("created_at")); ok {
				if d := int64(clock.Now().Sub(createdAt).Seconds()); d > 0 {
					elapsedS = d
				}
			}
			events := collectTransitionEvents(rules, sent, prevStatus, res.Status, prevExtState, res.ExternalState, nextDetail, elapsedS)
			nextNotifiedEvents := it.row.Str("notified_events_json")
			if len(events) > 0 {
				nextNotifiedEvents = encodeNotifiedEvents(sent)
			}
			if res.Status != prevStatus || res.ExternalState != prevExtState || nextDetail != prevDetail || needStartedAt || gpuJSON != "" || (res.LogPath != "" && res.LogPath != pyjson.Str(orEmpty(job.Value("log_path")))) || len(events) > 0 || res.LogTail != "" {
				var startedAt any
				if needStartedAt {
					startedAt = now
				}
				logPath := res.LogPath
				if logPath == "" {
					logPath = pyjson.Str(orEmpty(job.Value("log_path")))
				}
				if err := q.exec(`UPDATE gpu_jobs SET status=?, external_state=?, status_detail=?, log_path=?,
					log=CASE WHEN ? != '' THEN ? ELSE log END,
					gpu_indices=CASE WHEN ? != '' THEN ? ELSE gpu_indices END,
					started_at=COALESCE(?, started_at), last_heartbeat_at=?, last_poll_at=?,
					notified_events_json=?, poll_failures=0, updated_at=?
					WHERE id=? AND status IN ('queued','starting','running')`,
					res.Status, res.ExternalState, nextDetail, logPath,
					res.LogTail, res.LogTail,
					gpuJSON, gpuJSON, startedAt, now, now, nextNotifiedEvents, now, job.Value("id")); err != nil {
					return err
				}
				if len(events) > 0 {
					updatedJob := job.Copy()
					updatedJob.Set("status", res.Status)
					updatedJob.Set("external_state", res.ExternalState)
					updatedJob.Set("status_detail", nextDetail)
					if res.LogTail != "" {
						updatedJob.Set("log_tail", res.LogTail)
					}
					q.dispatchJobEvents(updatedJob, decodeWake(it.row.Str("wake")), events)
				}
			} else if res.Status == "running" || it.row.Str("execution_mode") == ExecutionModeExternalWatch {
				if err := q.exec(`UPDATE gpu_jobs SET poll_failures=0, last_heartbeat_at=?, last_poll_at=?
					WHERE id=? AND status IN ('queued','starting','running')`,
					now, now, job.Value("id")); err != nil {
					return err
				}
			}
			continue
		}

		// Terminal state: completed, errored, canceled.
		code := int64(0)
		if res.ExitCode != nil {
			code = *res.ExitCode
		} else if res.Status == "errored" {
			code = -1
		}
		errText := res.Error
		if res.Status == "errored" && errText == "" {
			errText = "remote process exited with code " + strconv.FormatInt(code, 10)
			if res.LogTail != "" {
				lines := pytext.SplitLines(res.LogTail, false)
				errText += ": " + lines[len(lines)-1]
			}
		}
		logPath := res.LogPath
		if logPath == "" {
			logPath = pyjson.Str(orEmpty(job.Value("log_path")))
		}
		termDetail := it.row.Str("status_detail")
		if res.StatusDetail != "" {
			termDetail = res.StatusDetail
		}
		termGPUJSON := gpuIndicesJSON(res.GPUIndices)
		if err := q.exec(`UPDATE gpu_jobs SET status=?, exit_code=?, external_state=?, status_detail=?,
			gpu_indices=CASE WHEN ? != '' THEN ? ELSE gpu_indices END,
			poll_failures=0, updated_at=?, ended_at=?, last_poll_at=?, callback_token_hash='',
			error=?, log=?, log_path=?
			WHERE id=? AND status IN ('queued','starting','running')`,
			res.Status, code, res.ExternalState, termDetail, termGPUJSON, termGPUJSON, now, now, now, pytext.Prefix(errText, 500), res.LogTail, logPath, job.Value("id")); err != nil {
			return err
		}
	}
	return nil
}
