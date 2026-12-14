// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"arkstudio/go/internal/api"
	"arkstudio/go/internal/api/apitest"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyurl"
	gpudom "arkstudio/go/internal/gpu"
	"arkstudio/go/internal/platform/pyerr"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/store"
)

// fakeCtx is an api.Ctx with a query string and a captured reply.
type fakeCtx struct {
	apitest.Ctx
	q    pyurl.Values
	sent *pyjson.Object
}

func (f *fakeCtx) Context() context.Context                     { return context.Background() }
func (f *fakeCtx) Query() pyurl.Values                          { return f.q }
func (f *fakeCtx) OK(d *pyjson.Object)                          { f.sent = d }
func (f *fakeCtx) Require(string) (*project.Project, error)     { return nil, api.Err(403, "no", "") }
func (f *fakeCtx) Actor() string                                { return "" }
func (f *fakeCtx) ReadJSON() (*pyjson.Object, error)            { return pyjson.NewObject(), nil }
func (f *fakeCtx) RequireTaskAgent() (*sessions.Session, error) { return nil, api.Err(403, "no", "") }
func (f *fakeCtx) BindTaskSession(*sessions.Session)            {}

func TestQueryInt(t *testing.T) {
	cases := []struct {
		q       pyurl.Values
		want    int64
		wantErr string
	}{
		{pyurl.Values{}, 100, ""},
		{pyurl.Values{"limit": {"5"}}, 5, ""},
		{pyurl.Values{"limit": {"0005"}}, 5, ""},
		{pyurl.Values{"limit": {"0"}}, 0, "limit must be between 1 and 500"},
		{pyurl.Values{"limit": {"501"}}, 0, "limit must be between 1 and 500"},
		{pyurl.Values{"limit": {"99999999999999999999"}}, 0, "limit must be between 1 and 500"},
		{pyurl.Values{"limit": {"-1"}}, 0, "limit must be an integer between 1 and 500"},
		{pyurl.Values{"limit": {"１"}}, 0, "limit must be an integer between 1 and 500"}, // ASCII digits only
		{pyurl.Values{"limit": {"1", "2"}}, 0, "limit must be an integer between 1 and 500"},
	}
	for _, tc := range cases {
		got, err := queryInt(&fakeCtx{q: tc.q}, "limit", 100, 1, 500)
		if tc.wantErr != "" {
			var ae *api.Error
			if !errors.As(err, &ae) || ae.Status != 400 || ae.Message != tc.wantErr {
				t.Errorf("%v: err %v, want 400 %q", tc.q, err, tc.wantErr)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%v: %d %v, want %d", tc.q, got, err, tc.want)
		}
	}
}

func TestListQuery(t *testing.T) {
	f, err := listQuery(&fakeCtx{q: pyurl.Values{"status": {"queued, running", "queued"}, "ids": {""}, "name": {"x"}}})
	if err != nil {
		t.Fatal(err)
	}
	if f.Status != "queued,running" || !f.HasIDs || len(f.IDs) != 0 || f.Name != "x" || f.Limit != int64(100) {
		t.Fatalf("%+v", f)
	}
	for q, msg := range map[string]string{"name": "name accepts one value", "status": "status must contain at least one job state"} {
		vals := pyurl.Values{q: {"a", "b"}}
		if q == "status" {
			vals = pyurl.Values{q: {" , "}}
		}
		var ae *api.Error
		if _, err := listQuery(&fakeCtx{q: vals}); !errors.As(err, &ae) || ae.Message != msg {
			t.Errorf("%s: %v", q, err)
		}
	}
}

func TestErrMapping(t *testing.T) {
	cases := []struct {
		in   error
		want string
	}{
		{&gpudom.Error{Status: 409, Message: "busy", Code: "GPU_BUSY"}, "api 409 busy GPU_BUSY"},
		{&gpudom.ValueError{Msg: "bad"}, "value bad"},
		{&gpudom.InternalError{Msg: "boom"}, "internal boom"},
		{&gpudom.OverflowError{Msg: "big"}, "internal big"},
		{&gpudom.PythonError{Type: "ValueError", Msg: "v"}, "value v"},
		{&gpudom.PythonError{Type: "KeyError", Msg: "k"}, "internal k"},
		{&gpudom.RecursionError{}, "internal maximum recursion depth exceeded"},
	}
	for _, tc := range cases {
		got := ""
		var ae *api.Error
		var ve *pyerr.ValueError
		var ie *pyerr.InternalError
		switch err := Err(tc.in); {
		case errors.As(err, &ae):
			got = "api " + pyjson.Str(int64(ae.Status)) + " " + ae.Message + " " + ae.Code
		case errors.As(err, &ve):
			got = "value " + ve.Message
		case errors.As(err, &ie):
			got = "internal " + ie.Message
		}
		if got != tc.want {
			t.Errorf("%T: %q, want %q", tc.in, got, tc.want)
		}
	}
	if Err(nil) != nil {
		t.Fatal("nil error must stay nil")
	}
	other := errors.New("x")
	if Err(other) != other {
		t.Fatal("unknown errors pass through")
	}
}

func TestPaths(t *testing.T) {
	for path, want := range map[string]bool{
		"/api/agent/v1/gpu/jobs/j1":      true,
		"/api/agent/v1/gpu/jobs/j1/logs": true,
		"/api/agent/v1/gpu/jobs/j1/x":    false,
		"/api/agent/v1/gpu/jobs":         false,
	} {
		if IsAgentJobPath(path) != want {
			t.Errorf("%s: %v", path, !want)
		}
	}
	// Unknown GPU paths are not taken (the router tries the next route).
	h := Handlers{Svc: func() *gpudom.Service { return &gpudom.Service{} }}
	if ok, _ := h.Get(&fakeCtx{}, "/api/gpu/nope"); ok {
		t.Fatal("unknown GET path taken")
	}
	if ok, _ := h.Post(&fakeCtx{}, "/api/gpu/nope", pyjson.NewObject()); ok {
		t.Fatal("unknown POST path taken")
	}
	if ok, _ := h.TaskPost(&fakeCtx{}, "/api/task-agent/v1/gpu/other"); ok {
		t.Fatal("unknown task POST path taken")
	}
	// Task-agent POST checks the session before anything else.
	ok, err := h.TaskPost(&fakeCtx{}, "/api/task-agent/v1/gpu/jobs")
	var ae *api.Error
	if !ok || !errors.As(err, &ae) || ae.Status != 403 {
		t.Fatalf("task post without session: %v %v", ok, err)
	}
	ok, err = h.TaskPost(&fakeCtx{}, "/api/task-agent/v1/gpu/workflows")
	if !ok || !errors.As(err, &ae) || ae.Status != 403 {
		t.Fatalf("task workflow post without session: %v %v", ok, err)
	}
}

func TestWorkflowRoutesAndGroupIDFilter(t *testing.T) {
	f, err := listQuery(&fakeCtx{q: pyurl.Values{"group_id": {"wf_123"}}})
	if err != nil || f.GroupID != "wf_123" {
		t.Fatalf("group_id filter: %+v %v", f, err)
	}
	h := Handlers{Svc: func() *gpudom.Service { return &gpudom.Service{} }}
	// POST /api/gpu/workflows and /api/agent/v1/gpu/workflows are recognized (return handled=true, 403 from fakeCtx.Require).
	for _, p := range []string{"/api/gpu/workflows"} {
		ok, err := h.Post(&fakeCtx{}, p, pyjson.NewObject("steps", []any{}))
		var ae *api.Error
		if !ok || !errors.As(err, &ae) || ae.Status != 403 {
			t.Fatalf("Post(%s): ok=%v err=%v", p, ok, err)
		}
	}
	ok, err := h.AgentPost(&fakeCtx{}, "/api/agent/v1/gpu/workflows", pyjson.NewObject("steps", []any{}))
	var ae *api.Error
	if !ok || !errors.As(err, &ae) || ae.Status != 403 {
		t.Fatalf("AgentPost(/api/agent/v1/gpu/workflows): ok=%v err=%v", ok, err)
	}
}

type actorCtx struct {
	fakeCtx
	actor string
	proj  *project.Project
}

func (a *actorCtx) Actor() string { return a.actor }
func (a *actorCtx) Require(string) (*project.Project, error) {
	if a.proj == nil {
		return nil, api.Err(403, "no", "")
	}
	return a.proj, nil
}

func testGPUServiceWithJob(t *testing.T, projectID, owner string) (*gpudom.Service, string) {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "gpu_servers.yaml")
	cfg := "enabled: true\nservers:\n  - name: box1\n    host: 10.0.0.1\n    scope: all\nqueue:\n  enabled: true\n"
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARK_GPU_QUEUE_DB", filepath.Join(dir, "queue.sqlite3"))
	svc := &gpudom.Service{ConfigPathOverride: cfgPath, Replay: true}
	t.Cleanup(svc.Close)
	job, err := svc.QueueSubmitFor(gpudom.Unscoped(), pyjson.NewObject(
		"server", "box1",
		"command", "python secret_train.py --api-key=xyz",
		"work_dir", "/home/alice/private",
		"env", pyjson.NewObject("SECRET_VAR", "topsecret"),
	), owner, projectID, "", "")
	if err != nil {
		t.Fatalf("QueueSubmitFor: %v", err)
	}
	return svc, pyjson.Str(job.Value("id"))
}

func TestGPUJobOwnershipCancelLogsRedactionAndSubmitForbidden(t *testing.T) {
	p := &project.Project{
		Path:     t.TempDir(),
		Manifest: store.NewManifest(pyjson.NewObject("id", "prj_gpu_auth")),
	}
	svc, jobID := testGPUServiceWithJob(t, p.ID(), "alice")

	makeHandlers := func(orgAdmin, projAdmin, canSubmit bool) Handlers {
		return Handlers{
			Svc: func() *gpudom.Service { return svc },
			Scope: func(*project.Project) (gpudom.Scope, error) {
				return gpudom.Scope{
					Registered:   []string{"box1"},
					Admin:        orgAdmin,
					AuthRequired: true,
					CanSubmit:    canSubmit,
					CanSubmitSet: true,
				}, nil
			},
			IsAdmin:        func() (bool, error) { return orgAdmin, nil },
			IsProjectAdmin: func(*project.Project) (bool, error) { return projAdmin, nil },
			AuthRequired:   func() bool { return true },
		}
	}

	// 1. Submit denied when CanSubmit=false -> 403 GPU_FORBIDDEN.
	hNoSubmit := makeHandlers(false, false, false)
	bobCtx := &actorCtx{actor: "bob", proj: p}
	if _, err := hNoSubmit.Post(bobCtx, "/api/gpu/jobs", pyjson.NewObject("command", "echo hi")); err == nil {
		t.Fatal("expected 403 GPU_FORBIDDEN on POST /api/gpu/jobs")
	} else {
		var ae *api.Error
		if !errors.As(err, &ae) || ae.Status != 403 || ae.Code != gpudom.CodeForbidden {
			t.Fatalf("POST /api/gpu/jobs err = %v, want 403 %s", err, gpudom.CodeForbidden)
		}
	}
	if _, err := hNoSubmit.Post(bobCtx, "/api/gpu/workflows", pyjson.NewObject("steps", []any{
		pyjson.NewObject("step_id", "s1", "command", "echo hi"),
	})); err == nil {
		t.Fatal("expected 403 GPU_FORBIDDEN on POST /api/gpu/workflows")
	} else {
		var ae *api.Error
		if !errors.As(err, &ae) || ae.Status != 403 || ae.Code != gpudom.CodeForbidden {
			t.Fatalf("POST /api/gpu/workflows err = %v, want 403 %s", err, gpudom.CodeForbidden)
		}
	}

	// 2. Non-owner regular member bob CANNOT view logs or cancel alice's job (403 FORBIDDEN).
	hMember := makeHandlers(false, false, true)
	for _, logPath := range []string{"/api/gpu/jobs/" + jobID + "/logs"} {
		_, err := hMember.Get(&actorCtx{actor: "bob", proj: p}, logPath)
		var ae *api.Error
		if !errors.As(err, &ae) || ae.Status != 403 || ae.Code != "FORBIDDEN" {
			t.Fatalf("bob GET %s: got %v, want 403 FORBIDDEN", logPath, err)
		}
	}
	if err := hMember.AgentGet(&actorCtx{actor: "bob", proj: p}, "/api/agent/v1/gpu/jobs/"+jobID+"/logs", p.ID()); err == nil {
		t.Fatal("bob agent logs should be 403")
	} else {
		var ae *api.Error
		if !errors.As(err, &ae) || ae.Status != 403 || ae.Code != "FORBIDDEN" {
			t.Fatalf("bob agent logs: got %v, want 403 FORBIDDEN", err)
		}
	}
	if _, err := hMember.Post(&actorCtx{actor: "bob", proj: p}, "/api/gpu/jobs/"+jobID+"/cancel", pyjson.NewObject()); err == nil {
		t.Fatal("bob cancel should be 403")
	} else {
		var ae *api.Error
		if !errors.As(err, &ae) || ae.Status != 403 || ae.Code != "FORBIDDEN" {
			t.Fatalf("bob cancel: got %v, want 403 FORBIDDEN", err)
		}
	}
	if _, err := hMember.AgentPost(&actorCtx{actor: "bob", proj: p}, "/api/agent/v1/gpu/jobs/"+jobID+"/cancel", pyjson.NewObject()); err == nil {
		t.Fatal("bob agent cancel should be 403")
	} else {
		var ae *api.Error
		if !errors.As(err, &ae) || ae.Status != 403 || ae.Code != "FORBIDDEN" {
			t.Fatalf("bob agent cancel: got %v, want 403 FORBIDDEN", err)
		}
	}

	// 3. Non-owner regular member bob CAN list queue metadata, with private command/env/logs redacted.
	listCtx := &actorCtx{actor: "bob", proj: p}
	if ok, err := hMember.Get(listCtx, "/api/gpu/jobs"); !ok || err != nil {
		t.Fatalf("bob GET /api/gpu/jobs: ok=%v err=%v", ok, err)
	}
	jobs := listCtx.sent.Value("jobs").([]any)
	if len(jobs) != 1 {
		t.Fatalf("expected 1 job, got %d", len(jobs))
	}
	j := jobs[0].(*pyjson.Object)
	if j.Value("id") != jobID || j.Value("owner") != "alice" || j.Value("redacted") != true {
		t.Fatalf("unexpected redacted metadata: %s", pyjson.Dumps(j))
	}
	if j.Value("command") != "" || j.Value("work_dir") != "" || j.Value("log") != "" {
		t.Fatalf("foreign job leaked private fields: %s", pyjson.Dumps(j))
	}

	// 4. Job owner alice CAN view logs and sees full unredacted job metadata.
	aliceCtx := &actorCtx{actor: "alice", proj: p}
	if ok, err := hMember.Get(aliceCtx, "/api/gpu/jobs/"+jobID+"/logs"); !ok || err != nil {
		t.Fatalf("alice logs: ok=%v err=%v", ok, err)
	}
	aliceJobCtx := &actorCtx{actor: "alice", proj: p}
	if ok, err := hMember.Get(aliceJobCtx, "/api/gpu/jobs/"+jobID); !ok || err != nil {
		t.Fatalf("alice job get: ok=%v err=%v", ok, err)
	}
	if aliceJobCtx.sent.Value("job").(*pyjson.Object).Value("command") != "python secret_train.py --api-key=xyz" {
		t.Fatalf("owner command was redacted unexpectedly: %s", pyjson.Dumps(aliceJobCtx.sent))
	}

	// 5. Project admin CAN view logs and cancel alice's job.
	hProjAdmin := makeHandlers(false, true, true)
	projAdminCtx := &actorCtx{actor: "padmin", proj: p}
	if ok, err := hProjAdmin.Get(projAdminCtx, "/api/gpu/jobs/"+jobID+"/logs"); !ok || err != nil {
		t.Fatalf("project admin logs: ok=%v err=%v", ok, err)
	}
	if ok, err := hProjAdmin.Post(projAdminCtx, "/api/gpu/jobs/"+jobID+"/cancel", pyjson.NewObject()); !ok || err != nil {
		t.Fatalf("project admin cancel: ok=%v err=%v", ok, err)
	}

	// 6. Retry endpoint enforces ownership (bob 403 FORBIDDEN), task-agent token rejected, and 409 QueueErrors map cleanly.
	if _, err := hMember.Post(&actorCtx{actor: "bob", proj: p}, "/api/gpu/jobs/"+jobID+"/retry", pyjson.NewObject()); err == nil {
		t.Fatal("bob retry should be 403")
	} else {
		var ae *api.Error
		if !errors.As(err, &ae) || ae.Status != 403 || ae.Code != "FORBIDDEN" {
			t.Fatalf("bob retry: got %v, want 403 FORBIDDEN", err)
		}
	}
	if _, err := hMember.AgentPost(&actorCtx{actor: "bob", proj: p}, "/api/agent/v1/gpu/jobs/"+jobID+"/retry", pyjson.NewObject()); err == nil {
		t.Fatal("bob agent retry should be 403")
	}
	if ok, err := hMember.TaskPost(&fakeCtx{}, "/api/task-agent/v1/gpu/jobs/"+jobID+"/retry"); !ok || err == nil {
		t.Fatalf("task-agent retry should be handled and rejected: ok=%v err=%v", ok, err)
	}
	for _, tc := range []struct {
		err  error
		code string
	}{
		{&gpudom.QueueError{Status: 409, Msg: "idempotency conflict: mismatch"}, gpudom.CodeIdempotencyConflict},
		{&gpudom.QueueError{Status: 409, Msg: "active job name conflict: job 'x' is active"}, gpudom.CodeActiveJobNameConflict},
		{&gpudom.QueueError{Status: 409, Msg: "cannot retry job g1: old instance is still alive"}, gpudom.CodeOldInstanceAlive},
	} {
		var ae *api.Error
		if !errors.As(Err(tc.err), &ae) || ae.Status != 409 || ae.Code != tc.code {
			t.Fatalf("Err(%v) = %v, want 409 %s", tc.err, Err(tc.err), tc.code)
		}
	}
}
