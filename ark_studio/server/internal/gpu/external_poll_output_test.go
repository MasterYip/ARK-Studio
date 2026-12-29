// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

// newPollAdapterQueue returns a queue with one running job whose adapter runs pollBody for each poll.
func newPollAdapterQueue(t *testing.T, pollBody string) (*Queue, string, *int) {
	t.Helper()
	script := filepath.Join(t.TempDir(), "adapter.sh")
	code := `#!/usr/bin/env bash
cat >/dev/null
case "$1" in
  probe) echo '{"ok":true,"gpus":[],"telemetry_level":"external"}' ;;
  submit) echo '{"external_id":"x1","external_state":"CPU_RUNNING","status":"running"}' ;;
  poll) ` + pollBody + ` ;;
  *) echo '{"ok":true}' ;;
esac
`
	if err := os.WriteFile(script, []byte(code), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg, _ := writeTempConfig(t, `enabled: true
servers:
  - name: s
    backend: external_script
    backend_config:
      script: `+script+`
      timeout_seconds: 15
      probe: true
queue:
  enabled: true
`)
	q, err := NewQueue(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(q.Close)
	finished := 0
	q.OnFinished = func(*pyjson.Object, Wake) error { finished++; return nil }
	job, err := q.Submit(pyjson.NewObject("server", "s", "job", "j", "command", "true", "gpu_count", int64(0)), false)
	if err != nil {
		t.Fatal(err)
	}
	id := pyjson.Str(job.Value("id"))
	if err := q.exec("UPDATE gpu_jobs SET notified=0, wake=? WHERE id=?", Wake{Session: "s_test"}.encode(), id); err != nil {
		t.Fatal(err)
	}
	return q, id, &finished
}

func tickAndGet(t *testing.T, q *Queue, id string, ticks int) *pyjson.Object {
	t.Helper()
	for range ticks {
		if err := q.Tick(); err != nil {
			t.Fatal(err)
		}
	}
	job, err := q.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func TestExternalPollFinishesJobWithLargeLogTail(t *testing.T) {
	for _, n := range []int{65300, 65536, 70577, 95576, 287580} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			q, id, finished := newPollAdapterQueue(t, fmt.Sprintf(
				`printf '{"external_id":"x1","status":"completed","external_state":"CPU_DONE","exit_code":0,"log_tail":"'; head -c %d /dev/zero | tr '\0' A; printf 'END"}\n'`, n))
			job := tickAndGet(t, q, id, 3)
			if job.Value("status") != "completed" || job.Value("external_state") != "CPU_DONE" {
				t.Fatalf("status=%v external_state=%v detail=%v", job.Value("status"), job.Value("external_state"), job.Value("status_detail"))
			}
			if *finished != 1 {
				t.Fatalf("completion callback ran %d times, want 1", *finished)
			}
			if tail := pyjson.Str(job.Value("log_tail")); len(tail) != 8192 || !strings.HasSuffix(tail, "END") {
				t.Fatalf("stored log tail: len=%d", len(tail))
			}
		})
	}
}

func TestExternalPollOversizedReplyIsNamedAndNotStored(t *testing.T) {
	q, id, _ := newPollAdapterQueue(t, fmt.Sprintf(`head -c %d /dev/zero | tr '\0' A`, maxAdapterStdoutBytes+1))
	job := tickAndGet(t, q, id, 5)
	detail := pyjson.Str(job.Value("status_detail"))
	if job.Value("status") != "running" || !strings.Contains(detail, "command output exceeded 4 MiB") {
		t.Fatalf("status=%v detail=%q", job.Value("status"), detail)
	}
}

func TestExternalPollFailureReasonShownThenCleared(t *testing.T) {
	flag := filepath.Join(t.TempDir(), "state")
	set := func(v string) {
		if err := os.WriteFile(flag, []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	set("ok")
	q, id, _ := newPollAdapterQueue(t, `case "$(cat `+ShlexQuote(flag)+`)" in
    ok) echo '{"external_id":"x1","status":"running","external_state":"CPU_RUNNING","status_detail":"step 5"}' ;;
    quiet) echo '{"external_id":"x1","status":"running","external_state":"CPU_RUNNING"}' ;;
    done) echo '{"external_id":"x1","status":"completed","external_state":"CPU_DONE","exit_code":0}' ;;
    *) echo '{"ok":false,"error":"ARK worker API unreachable"}'; exit 1 ;;
  esac`)
	detail := func(ticks int) string { return pyjson.Str(tickAndGet(t, q, id, ticks).Value("status_detail")) }
	if got := detail(2); got != "step 5" {
		t.Fatalf("healthy detail=%q", got)
	}
	set("fail")
	if got := detail(2); got != "step 5" {
		t.Fatalf("two failures must stay quiet, detail=%q", got)
	}
	if got := detail(1); !strings.Contains(got, "3 status checks in a row failed") || !strings.Contains(got, "ARK worker API unreachable") {
		t.Fatalf("detail after 3 failures=%q", got)
	}
	set("quiet")
	if got := detail(1); got != "step 5" {
		t.Fatalf("detail after recovery=%q", got)
	}
	set("fail")
	detail(4)
	set("done")
	job := tickAndGet(t, q, id, 1)
	if job.Value("status") != "completed" || pyjson.Str(job.Value("status_detail")) != "step 5" {
		t.Fatalf("status=%v detail=%v", job.Value("status"), job.Value("status_detail"))
	}
	for _, key := range []string{"poll_failures", "poll_error"} {
		if _, ok := job.Get(key); ok {
			t.Fatalf("internal column %s exposed", key)
		}
	}
}
