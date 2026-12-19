// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
)

func TestExternalScriptSubmitTimeoutConfigAndYAMLRoundTrip(t *testing.T) {
	rawYAML := `enabled: true
servers:
  - name: qz-h200-4x
    backend: external_script
    backend_config:
      script: /usr/local/bin/mock-sched.py
      timeout_seconds: 45
      submit_timeout_seconds: 180
      probe: true
queue:
  enabled: true
`
	parsed, err := ParseYAML(rawYAML)
	if err != nil {
		t.Fatalf("ParseYAML failed: %v", err)
	}
	cfg, err := Validate(parsed)
	if err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	srvs := cfg.Value("servers").([]any)
	srv := srvs[0].(*pyjson.Object)
	bc := ServerBackendConfig(srv)
	if got := bc.Value("timeout_seconds"); got != int64(45) {
		t.Fatalf("timeout_seconds = %v, want 45", got)
	}
	if got := bc.Value("submit_timeout_seconds"); got != int64(180) {
		t.Fatalf("submit_timeout_seconds = %v, want 180", got)
	}

	// Round-trip through FormatConfigYAML -> ParseYAML -> Validate.
	formatted := FormatConfigYAML(cfg)
	if !strings.Contains(formatted, "submit_timeout_seconds: 180") {
		t.Fatalf("FormatConfigYAML omitted submit_timeout_seconds:\n%s", formatted)
	}
	rtParsed, err := ParseYAML(formatted)
	if err != nil {
		t.Fatalf("round-trip ParseYAML failed: %v", err)
	}
	rtCfg, err := Validate(rtParsed)
	if err != nil {
		t.Fatalf("round-trip Validate failed: %v", err)
	}
	rtSrv := rtCfg.Value("servers").([]any)[0].(*pyjson.Object)
	if got := ServerBackendConfig(rtSrv).Value("submit_timeout_seconds"); got != int64(180) {
		t.Fatalf("round-trip submit_timeout_seconds = %v, want 180", got)
	}

	// Out-of-range values rejected.
	for _, bad := range []string{"0", "601", "-5"} {
		badYAML := strings.ReplaceAll(rawYAML, "submit_timeout_seconds: 180", "submit_timeout_seconds: "+bad)
		p, err := ParseYAML(badYAML)
		if err != nil {
			continue
		}
		if _, err := Validate(p); err == nil {
			t.Fatalf("expected validation error for submit_timeout_seconds=%s", bad)
		}
	}

	// Verify Launch uses submit_timeout_seconds (180), while Probe/Poll/Cancel keep timeout_seconds (45).
	timeoutsByAction := map[string]int{}
	b := &externalScriptBackend{
		deps: BackendDeps{
			ExecEnvRunner: func(_ context.Context, _ string, args []string, _ []byte, _ []string, timeout int) CommandResult {
				action := args[0]
				timeoutsByAction[action] = timeout
				switch action {
				case "submit":
					return CommandResult{Stdout: `{"ok":true,"external_id":"j_1","status":"running"}`}
				case "poll":
					return CommandResult{Stdout: `{"ok":true,"external_id":"j_1","status":"running"}`}
				case "probe":
					return CommandResult{Stdout: `{"ok":true,"gpus":[]}`}
				default:
					return CommandResult{Stdout: `{"ok":true}`}
				}
			},
		},
	}
	job := pyjson.NewObject("id", "gpu_t1", "external_id", "j_1", "command", "echo hi")
	if _, err := b.Launch(context.Background(), srv, job, cfg, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Probe(context.Background(), srv, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Poll(context.Background(), srv, job, cfg); err != nil {
		t.Fatal(err)
	}
	if err := b.Cancel(context.Background(), srv, job, cfg); err != nil {
		t.Fatal(err)
	}
	if timeoutsByAction["submit"] != 180 {
		t.Fatalf("submit timeout = %d, want 180", timeoutsByAction["submit"])
	}
	for _, act := range []string{"probe", "poll", "cancel"} {
		if timeoutsByAction[act] != 45 {
			t.Fatalf("%s timeout = %d, want 45", act, timeoutsByAction[act])
		}
	}

	// When submit_timeout_seconds is omitted, Launch falls back to timeout_seconds.
	srvFallback := srv.Copy()
	srvFallback.Set("backend_config", pyjson.NewObject("script", "/usr/local/bin/mock-sched.py", "timeout_seconds", int64(45)))
	timeoutsByAction["submit"] = 0
	if _, err := b.Launch(context.Background(), srvFallback, job, cfg, nil); err != nil {
		t.Fatal(err)
	}
	if timeoutsByAction["submit"] != 45 {
		t.Fatalf("fallback submit timeout = %d, want 45", timeoutsByAction["submit"])
	}
}

func TestExternalScriptGPUIndicesPersistedAcrossLifecycle(t *testing.T) {
	cfgPath, _ := writeTempConfig(t, `enabled: true
servers:
  - name: qz-h200
    backend: external_script
    backend_config:
      script: /usr/local/bin/mock-qz.py
      timeout_seconds: 30
      submit_timeout_seconds: 120
      probe: true
queue:
  enabled: true
`)
	pollStep := 0
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	q.ExecEnvRunner = func(_ context.Context, _ string, args []string, _ []byte, _ []string, _ int) CommandResult {
		switch args[0] {
		case "probe":
			return CommandResult{Stdout: `{"ok":true,"telemetry_level":"rich","gpus":[{"index":0},{"index":1},{"index":2},{"index":3}]}`}
		case "submit":
			return CommandResult{Stdout: `{"ok":true,"external_id":"j_gpu_1","status":"queued","external_state":"PENDING","gpu_indices":[3,1,1]}`}
		case "poll":
			pollStep++
			switch pollStep {
			case 1:
				return CommandResult{Stdout: `{"ok":true,"external_id":"j_gpu_1","status":"running","external_state":"RUNNING","gpu_indices":[3,0,2,1]}`}
			case 2:
				// Omit gpu_indices -> must preserve existing [0,1,2,3].
				return CommandResult{Stdout: `{"ok":true,"external_id":"j_gpu_1","status":"running","external_state":"RUNNING"}`}
			default:
				return CommandResult{Stdout: `{"ok":true,"external_id":"j_gpu_1","status":"completed","external_state":"DONE","exit_code":0,"gpu_indices":[0,1,2,3]}`}
			}
		}
		return CommandResult{Stdout: `{"ok":true}`}
	}

	job, err := q.Submit(pyjson.NewObject("server", "qz-h200", "job", "train-4x", "command", "train.sh"), false)
	if err != nil {
		t.Fatal(err)
	}
	jid := pyjson.Str(job.Value("id"))

	// Tick 1: submit returns queued + [3,1,1] -> stored sorted/deduped [1,3].
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	j1, _ := q.Get(jid)
	if got := parseGPUIndices(j1.Value("gpu_indices")); !sameIntSlices(got, []int{1, 3}) {
		t.Fatalf("after submit gpu_indices = %v, want [1 3]", got)
	}

	// Tick 2: poll transitions to running + [3,0,2,1] -> stored [0,1,2,3].
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	j2, _ := q.Get(jid)
	if j2.Value("status") != "running" {
		t.Fatalf("after poll 1 status = %v, want running", j2.Value("status"))
	}
	if got := parseGPUIndices(j2.Value("gpu_indices")); !sameIntSlices(got, []int{0, 1, 2, 3}) {
		t.Fatalf("after poll 1 gpu_indices = %v, want [0 1 2 3]", got)
	}

	// Tick 3: poll omits gpu_indices -> existing [0,1,2,3] preserved.
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	j3, _ := q.Get(jid)
	if got := parseGPUIndices(j3.Value("gpu_indices")); !sameIntSlices(got, []int{0, 1, 2, 3}) {
		t.Fatalf("after poll 2 gpu_indices = %v, want [0 1 2 3]", got)
	}

	// Tick 4: completed preserves [0,1,2,3].
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	j4, _ := q.Get(jid)
	if j4.Value("status") != "completed" || !sameIntSlices(parseGPUIndices(j4.Value("gpu_indices")), []int{0, 1, 2, 3}) {
		t.Fatalf("after completed: %s", string(pyjson.Dumps(j4)))
	}
}

func TestExternalScriptSubmitTimeoutImmediateAdoptAndCancelRace(t *testing.T) {
	cfgPath, _ := writeTempConfig(t, `enabled: true
servers:
  - name: qz-h200
    backend: external_script
    backend_config:
      script: /usr/local/bin/mock-qz.py
      timeout_seconds: 45
      submit_timeout_seconds: 180
      probe: true
queue:
  enabled: true
`)

	t.Run("immediate_adopt_running_on_timeout", func(t *testing.T) {
		var mu sync.Mutex
		var pollReqs []*pyjson.Object
		q, err := NewQueue(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		defer q.Close()
		q.ExecEnvRunner = func(_ context.Context, _ string, args []string, stdin []byte, _ []string, _ int) CommandResult {
			switch args[0] {
			case "probe":
				return CommandResult{Stdout: `{"ok":true,"gpus":[]}`}
			case "submit":
				return CommandResult{ReturnCode: -1, ErrorKind: "timeout", Message: "command timed out after 180s"}
			case "poll":
				obj, _ := pyjson.LoadsObject(string(stdin))
				mu.Lock()
				pollReqs = append(pollReqs, obj)
				mu.Unlock()
				return CommandResult{Stdout: `{"ok":true,"external_id":"j_adopt_1","status":"running","external_state":"RUNNING","gpu_indices":[0,1,2,3],"log_path":"/logs/j1.log"}`}
			}
			return CommandResult{Stdout: `{"ok":true}`}
		}

		job, err := q.Submit(pyjson.NewObject("server", "qz-h200", "job", "adopt-run", "command", "run.sh"), false)
		if err != nil {
			t.Fatal(err)
		}
		jid := pyjson.Str(job.Value("id"))
		if err := q.Tick(); err != nil {
			t.Fatal(err)
		}
		got, _ := q.Get(jid)
		if got.Value("status") != "running" || got.Value("external_id") != "j_adopt_1" || got.Value("external_state") != "RUNNING" {
			t.Fatalf("expected adopted running job, got: %s", string(pyjson.Dumps(got)))
		}
		if pyjson.Str(orEmpty(got.Value("error"))) != "" {
			t.Fatalf("adopted job should clear error, got %q", got.Value("error"))
		}
		if !sameIntSlices(parseGPUIndices(got.Value("gpu_indices")), []int{0, 1, 2, 3}) {
			t.Fatalf("adopted gpu_indices = %v, want [0 1 2 3]", got.Value("gpu_indices"))
		}
		if len(pollReqs) != 1 || !pyjson.Truthy(pollReqs[0].Value("adopt")) || pyjson.Str(pollReqs[0].Value("job_id")) != jid {
			t.Fatalf("expected adopt=true poll request with job_id=%s, got %v", jid, pollReqs)
		}
	})

	t.Run("immediate_adopt_queued_and_cancel_race", func(t *testing.T) {
		var mu sync.Mutex
		var canceledExtID string
		q, err := NewQueue(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		defer q.Close()

		var submittedJobID string
		q.ExecEnvRunner = func(_ context.Context, _ string, args []string, stdin []byte, _ []string, _ int) CommandResult {
			switch args[0] {
			case "probe":
				return CommandResult{Stdout: `{"ok":true,"gpus":[]}`}
			case "submit":
				// Simulate user calling Cancel() while submit is in flight and times out.
				if _, cErr := q.Cancel(submittedJobID); cErr != nil {
					t.Errorf("Cancel during launch failed: %v", cErr)
				}
				return CommandResult{ReturnCode: -1, ErrorKind: "timeout", Message: "command timed out after 180s"}
			case "poll":
				return CommandResult{Stdout: `{"ok":true,"external_id":"j_race_cancel","status":"queued","external_state":"PENDING"}`}
			case "cancel":
				obj, _ := pyjson.LoadsObject(string(stdin))
				mu.Lock()
				canceledExtID = pyjson.Str(obj.Value("external_id"))
				mu.Unlock()
				return CommandResult{Stdout: `{"ok":true}`}
			}
			return CommandResult{Stdout: `{"ok":true}`}
		}

		job, err := q.Submit(pyjson.NewObject("server", "qz-h200", "job", "race-cancel", "command", "run.sh"), false)
		if err != nil {
			t.Fatal(err)
		}
		submittedJobID = pyjson.Str(job.Value("id"))
		if err := q.Tick(); err != nil {
			t.Fatal(err)
		}
		got, _ := q.Get(submittedJobID)
		if got.Value("status") != "canceled" {
			t.Fatalf("expected canceled status after race, got %s", string(pyjson.Dumps(got)))
		}
		if canceledExtID != "j_race_cancel" {
			t.Fatalf("expected backend.Cancel called with adopted external_id j_race_cancel, got %q", canceledExtID)
		}
	})
}

func TestExternalScriptSubmitTimeoutDelayedGraceAdoptionAndDynamicReapStarting(t *testing.T) {
	cfgPath, _ := writeTempConfig(t, `enabled: true
servers:
  - name: qz-h200
    backend: external_script
    backend_config:
      script: /usr/local/bin/mock-qz.py
      timeout_seconds: 45
      submit_timeout_seconds: 180
      probe: true
queue:
  enabled: true
`)

	base := time.Date(2026, 12, 15, 1, 32, 0, 0, time.UTC)
	now := base
	clock.SetReplay(&now)
	defer clock.SetReplay(nil)

	t.Run("delayed_materialization_adopted_without_pid_and_no_premature_reap", func(t *testing.T) {
		pollCalls := 0
		remoteReady := false
		q, err := NewQueue(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		defer q.Close()
		q.ExecEnvRunner = func(_ context.Context, _ string, args []string, _ []byte, _ []string, _ int) CommandResult {
			switch args[0] {
			case "probe":
				return CommandResult{Stdout: `{"ok":true,"gpus":[]}`}
			case "submit":
				return CommandResult{ReturnCode: -1, ErrorKind: "timeout", Message: "command timed out after 180s"}
			case "poll":
				pollCalls++
				if !remoteReady {
					return CommandResult{Stdout: `{"ok":true,"status":"unknown"}`}
				}
				return CommandResult{Stdout: `{"ok":true,"external_id":"j_delayed_4","status":"running","external_state":"RUNNING","gpu_indices":[0,1,2,3],"log_path":"/logs/j4.log"}`}
			}
			return CommandResult{Stdout: `{"ok":true}`}
		}

		job, err := q.Submit(pyjson.NewObject("server", "qz-h200", "job", "delayed-qz", "command", "train.sh"), false)
		if err != nil {
			t.Fatal(err)
		}
		jid := pyjson.Str(job.Value("id"))

		// Tick 1 at T+0: submit times out, immediate adopt poll sees unknown -> stays starting (grace).
		if err := q.Tick(); err != nil {
			t.Fatal(err)
		}
		j1, _ := q.Get(jid)
		if j1.Value("status") != "starting" {
			t.Fatalf("after timeout + unknown immediate adopt: expected starting, got %s", string(pyjson.Dumps(j1)))
		}
		if pollCalls != 1 {
			t.Fatalf("expected 1 immediate reconcile poll, got %d", pollCalls)
		}

		// At T+150s (< submit_timeout_seconds 180 + 30 = 210s): reapStarting must NOT fire prematurely!
		now = base.Add(150 * time.Second)
		clock.SetReplay(&now)
		if err := q.Tick(); err != nil {
			t.Fatal(err)
		}
		if pollCalls != 1 {
			t.Fatalf("reapStarting fired prematurely at 150s (< 210s threshold): pollCalls=%d", pollCalls)
		}

		// At T+215s (>= 210s): first reapStarting poll sees unknown -> poll_failures=1, stays starting.
		now = base.Add(215 * time.Second)
		clock.SetReplay(&now)
		if err := q.Tick(); err != nil {
			t.Fatal(err)
		}
		j2, _ := q.Get(jid)
		if j2.Value("status") != "starting" || pollCalls != 2 {
			t.Fatalf("reapStarting tick 1: status=%v pollCalls=%d", j2.Value("status"), pollCalls)
		}

		// At T+230s: remote qzctl has created job (no local PID!) -> adopted cleanly.
		remoteReady = true
		now = base.Add(230 * time.Second)
		clock.SetReplay(&now)
		if err := q.Tick(); err != nil {
			t.Fatal(err)
		}
		j3, _ := q.Get(jid)
		if j3.Value("status") != "running" || j3.Value("external_id") != "j_delayed_4" {
			t.Fatalf("expected PID-less external adoption to running, got %s", string(pyjson.Dumps(j3)))
		}
		if pyjson.Str(orEmpty(j3.Value("error"))) != "" {
			t.Fatalf("expected error cleared after adoption, got %q", j3.Value("error"))
		}
		if !sameIntSlices(parseGPUIndices(j3.Value("gpu_indices")), []int{0, 1, 2, 3}) {
			t.Fatalf("expected adopted gpu_indices [0 1 2 3], got %v", j3.Value("gpu_indices"))
		}
	})

	t.Run("timeout_grace_expires_to_errored_with_timeout_message", func(t *testing.T) {
		now = base
		clock.SetReplay(&now)
		q, err := NewQueue(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		defer q.Close()
		q.ExecEnvRunner = func(_ context.Context, _ string, args []string, _ []byte, _ []string, _ int) CommandResult {
			switch args[0] {
			case "probe":
				return CommandResult{Stdout: `{"ok":true,"gpus":[]}`}
			case "submit":
				return CommandResult{ReturnCode: -1, ErrorKind: "timeout", Message: "command timed out after 180s"}
			case "poll":
				return CommandResult{Stdout: `{"ok":true,"status":"unknown"}`}
			}
			return CommandResult{Stdout: `{"ok":true}`}
		}
		job, err := q.Submit(pyjson.NewObject("server", "qz-h200", "job", "never-born", "command", "train.sh"), false)
		if err != nil {
			t.Fatal(err)
		}
		jid := pyjson.Str(job.Value("id"))
		if err := q.Tick(); err != nil {
			t.Fatal(err)
		}
		// Advance past 210s stale threshold; 3 unknown polls deterministically close as errored.
		now = base.Add(220 * time.Second)
		clock.SetReplay(&now)
		for i := 0; i < 3; i++ {
			if err := q.Tick(); err != nil {
				t.Fatal(err)
			}
		}
		got, _ := q.Get(jid)
		if got.Value("status") != "errored" {
			t.Fatalf("expected errored after 3 grace polls, got %s", string(pyjson.Dumps(got)))
		}
		if !strings.Contains(pyjson.Str(got.Value("error")), "command timed out after 180s") {
			t.Fatalf("expected preserved timeout error message, got %q", got.Value("error"))
		}
	})
}

func TestExternalScriptLegacyAdapterBackwardCompatOnAdopt(t *testing.T) {
	cfgPath, _ := writeTempConfig(t, `enabled: true
servers:
  - name: legacy-ext
    backend: external_script
    backend_config:
      script: /usr/local/bin/legacy-adapter.sh
      timeout_seconds: 30
      probe: true
queue:
  enabled: true
`)
	srv := pyjson.NewObject(
		"name", "legacy-ext",
		"backend", "external_script",
		"backend_config", pyjson.NewObject("script", "/usr/local/bin/legacy-adapter.sh", "timeout_seconds", int64(30)),
	)

	// Legacy adapter returns status="errored" WITHOUT external_id when called with empty external_id.
	b := &externalScriptBackend{
		deps: BackendDeps{
			ExecEnvRunner: func(_ context.Context, _ string, _ []string, _ []byte, _ []string, _ int) CommandResult {
				return CommandResult{Stdout: `{"ok":false,"status":"errored","error":"missing external_id"}`}
			},
		},
	}
	res, err := b.Poll(context.Background(), srv, pyjson.NewObject("id", "gpu_legacy_1"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Unknown {
		t.Fatalf("legacy adopt poll without valid external_id must return Unknown=true, got %+v", res)
	}

	// Non-timeout submit failure (e.g. scheduler rejected) fails fast immediately to errored.
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	q.ExecEnvRunner = func(_ context.Context, _ string, args []string, _ []byte, _ []string, _ int) CommandResult {
		switch args[0] {
		case "probe":
			return CommandResult{Stdout: `{"ok":true,"gpus":[]}`}
		case "submit":
			return CommandResult{ReturnCode: 1, ErrorKind: "command_failed", Message: "quota exceeded"}
		case "poll":
			return CommandResult{Stdout: `{"ok":false,"status":"errored","error":"missing external_id"}`}
		}
		return CommandResult{Stdout: `{"ok":true}`}
	}
	job, err := q.Submit(pyjson.NewObject("server", "legacy-ext", "job", "bad-quota", "command", "run.sh"), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	got, _ := q.Get(pyjson.Str(job.Value("id")))
	if got.Value("status") != "errored" || !strings.Contains(pyjson.Str(got.Value("error")), "quota exceeded") {
		t.Fatalf("non-timeout error should fail fast to errored, got %s", string(pyjson.Dumps(got)))
	}
}
