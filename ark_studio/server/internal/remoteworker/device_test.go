// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package remoteworker

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/wsock"
)

func TestDeviceModeExecFSJobsAndRegistryPersistence(t *testing.T) {
	mirrorRoot := t.TempDir()
	workRoot := t.TempDir()
	stateDir := t.TempDir()

	hub := NewHub(mirrorRoot)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := wsock.Accept(w, r)
		if err != nil {
			return
		}
		owner := r.Header.Get("X-Test-Owner")
		if owner == "" {
			owner = "alice"
		}
		_ = hub.ServeConn(r.Context(), conn, owner)
	}))
	defer srv.Close()

	client, err := NewClient(ClientConfig{
		ServerURL:         srv.URL,
		WorkerID:          "dev-lab-01",
		Name:              "Lab Box 01",
		Mode:              ModeDevice,
		Scope:             ScopeProject,
		ProjectID:         "prj_alpha",
		WorkRoots:         []string{workRoot},
		StateDir:          stateDir,
		AllowExec:         true,
		TelemetryInterval: 500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewClient(ModeDevice): %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		_ = client.Run(ctx)
		close(done)
	}()

	// Wait for online registration.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if info, ok := hub.GetVisibleWorker(DeviceAccessScope{Actor: "alice"}, "dev-lab-01"); ok && info.Online {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Scope visibility: owner sees it, project member sees it, unrelated user does not.
	if devs := hub.ListVisibleWorkers(DeviceAccessScope{Actor: "alice"}); len(devs) != 1 || devs[0].Mode != ModeDevice || devs[0].MirrorDir != "" {
		t.Fatalf("expected 1 zero-mirror device for alice, got %+v", devs)
	}
	if devs := hub.ListVisibleWorkers(DeviceAccessScope{Actor: "bob", ProjectID: "prj_alpha"}); len(devs) != 1 {
		t.Fatalf("expected bob in prj_alpha to see project-scoped device, got %+v", devs)
	}
	if devs := hub.ListVisibleWorkers(DeviceAccessScope{Actor: "bob", ProjectID: "prj_other"}); len(devs) != 0 {
		t.Fatalf("expected bob in prj_other NOT to see prj_alpha device, got %+v", devs)
	}

	sc := DeviceAccessScope{Actor: "bob", ProjectID: "prj_alpha"}

	// Synchronous SSH-equivalent exec.run
	execRes, err := hub.ExecRun(ctx, sc, "dev-lab-01", ExecRunPayload{Cmd: "echo hello-tunnel && pwd"})
	if err != nil {
		t.Fatalf("ExecRun: %v", err)
	}
	if execRes.ExitCode != 0 || !strings.Contains(execRes.Stdout, "hello-tunnel") {
		t.Fatalf("unexpected ExecRun result: %+v", execRes)
	}

	// Sandboxed FS write, stat, list, read (utf8 & base64), and path escape rejection.
	wr, err := hub.FSWrite(ctx, sc, "dev-lab-01", FSWritePayload{
		Path:     "sub/hello.txt",
		Content:  "hello-fs",
		MkdirAll: true,
	})
	if err != nil || wr.BytesWritten != 8 {
		t.Fatalf("FSWrite: %+v err=%v", wr, err)
	}
	st, err := hub.FSStat(ctx, sc, "dev-lab-01", FSStatPayload{Path: "sub/hello.txt"})
	if err != nil || !st.Exists || st.Entry == nil || st.Entry.Size != 8 {
		t.Fatalf("FSStat: %+v err=%v", st, err)
	}
	ls, err := hub.FSList(ctx, sc, "dev-lab-01", FSListPayload{Path: "sub"})
	if err != nil || len(ls.Entries) != 1 || ls.Entries[0].Name != "hello.txt" {
		t.Fatalf("FSList: %+v err=%v", ls, err)
	}
	rd, err := hub.FSRead(ctx, sc, "dev-lab-01", FSReadPayload{Path: "sub/hello.txt"})
	if err != nil || rd.Content != "hello-fs" || !rd.EOF {
		t.Fatalf("FSRead utf8: %+v err=%v", rd, err)
	}
	rdb, err := hub.FSRead(ctx, sc, "dev-lab-01", FSReadPayload{Path: "sub/hello.txt", Encoding: "base64"})
	if err != nil || rdb.ContentB64 != base64.StdEncoding.EncodeToString([]byte("hello-fs")) {
		t.Fatalf("FSRead base64: %+v err=%v", rdb, err)
	}
	if _, err := hub.FSRead(ctx, sc, "dev-lab-01", FSReadPayload{Path: "../../etc/passwd"}); err == nil {
		t.Fatal("expected path escape rejection for ../../etc/passwd")
	}

	// Detached background job via unified device job RPC
	launched, err := hub.LaunchDeviceJob(ctx, sc, "dev-lab-01", JobLaunchPayload{
		Command: "echo detached-ok",
		WorkDir: workRoot,
	})
	if err != nil || launched.JobID == "" {
		t.Fatalf("LaunchDeviceJob: %+v err=%v", launched, err)
	}
	var finalState ManagedJobState
	for i := 0; i < 40; i++ {
		finalState, err = hub.PollDeviceJob(ctx, sc, "dev-lab-01", launched.JobID)
		if err == nil && finalState.Status == "completed" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if finalState.Status != "completed" {
		t.Fatalf("expected detached job completed, got %+v", finalState)
	}
	logs, err := hub.DeviceJobLogs(ctx, sc, "dev-lab-01", launched.JobID, 20)
	if err != nil || !strings.Contains(logs.Text, "detached-ok") {
		t.Fatalf("DeviceJobLogs: %+v err=%v", logs, err)
	}

	// Disconnect client and verify persistence across simulated server restart (NewHub).
	cancel()
	<-done
	time.Sleep(100 * time.Millisecond)

	restarted := NewHub(mirrorRoot)
	devs := restarted.ListVisibleWorkers(DeviceAccessScope{Actor: "alice"})
	if len(devs) != 1 || devs[0].ID != "dev-lab-01" || devs[0].Online {
		t.Fatalf("expected persisted offline device after Hub restart, got %+v", devs)
	}
	if err := restarted.ForgetDevice("bob", "dev-lab-01"); err == nil {
		t.Fatal("expected non-owner ForgetDevice to fail")
	}
	if err := restarted.ForgetDevice("alice", "dev-lab-01"); err != nil {
		t.Fatalf("ForgetDevice(alice): %v", err)
	}
	if got := restarted.ListVisibleWorkers(DeviceAccessScope{Actor: "alice"}); len(got) != 0 {
		t.Fatalf("expected 0 devices after ForgetDevice, got %+v", got)
	}
	if _, err := os.Stat(filepath.Join(mirrorRoot, "device_registry.json")); err != nil {
		t.Fatalf("expected registry file on disk: %v", err)
	}
}
