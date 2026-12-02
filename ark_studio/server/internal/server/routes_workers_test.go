package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/remoteworker"
)

func TestWorkerRoutesGoOnlyListed(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range GoOnlyRoutes {
		seen[r.ID] = true
	}
	for _, want := range []string{
		"goonly:exact:" + agentWorkersWSPath,
		"goonly:exact:" + agentWorkersPath,
		"goonly:exact:" + workersPath,
	} {
		if !seen[want] {
			t.Errorf("%s missing from GoOnlyRoutes", want)
		}
	}
}

func TestWorkerRoutesEndToEndOverHTTPS(t *testing.T) {
	root := t.TempDir()
	app, err := NewApp(Config{
		Root:         filepath.Join(root, "projects"),
		SessionsRoot: filepath.Join(root, "sessions"),
		NoDemo:       true,
	}, nil)
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}
	app.Workers.SetSyncInterval(50 * time.Millisecond)

	ts := httptest.NewTLSServer(app)
	defer ts.Close()
	app.Bind("127.0.0.1", ts.Listener.Addr().(*net.TCPAddr).Port)

	localDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(localDir, "README.md"), []byte("hello-ark-worker"), 0o644); err != nil {
		t.Fatal(err)
	}

	client, err := remoteworker.NewClient(remoteworker.ClientConfig{
		ServerURL:    ts.URL,
		Token:        app.AgentToken(),
		Dir:          localDir,
		WorkerID:     "dev-laptop",
		Name:         "DevLaptop",
		AllowExec:    true,
		SyncInterval: 50 * time.Millisecond,
		TLSConfig:    &tls.Config{InsecureSkipVerify: true},
		Logf:         func(f string, a ...any) { t.Logf("worker: "+f, a...) },
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		rerr := client.RunOnce(ctx)
		t.Logf("RunOnce exited: %v", rerr)
		done <- rerr
	}()
	defer func() {
		cancel()
		<-done
	}()

	httpClient := ts.Client()
	doJSON := func(method, path string, body string) (int, map[string]any) {
		t.Helper()
		var rdr *strings.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		} else {
			rdr = strings.NewReader("")
		}
		req, err := http.NewRequest(method, ts.URL+path, rdr)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+app.AgentToken())
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	// 1. Poll GET /api/agent/v1/workers until dev-laptop is online and mirrored.
	var mirrorDir string
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		code, out := doJSON("GET", "/api/agent/v1/workers", "")
		if code == 200 {
			if list, ok := out["workers"].([]any); ok && len(list) == 1 {
				w := list[0].(map[string]any)
				if w["online"] == true {
					mirrorDir, _ = w["mirror_dir"].(string)
					if b, err := os.ReadFile(filepath.Join(mirrorDir, "README.md")); err == nil && string(b) == "hello-ark-worker" {
						break
					}
				}
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	if mirrorDir == "" {
		t.Fatal("worker never came online or mirrored README.md")
	}

	// 2. Write a file in mirror_dir and trigger sync -> appears on localDir.
	if err := os.WriteFile(filepath.Join(mirrorDir, "from_server.txt"), []byte("synced-back"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _ := doJSON("POST", "/api/agent/v1/workers/dev-laptop/sync", `{}`)
	if code != 200 {
		t.Fatalf("sync returned %d", code)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(filepath.Join(localDir, "from_server.txt")); err == nil && string(b) == "synced-back" {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if b, err := os.ReadFile(filepath.Join(localDir, "from_server.txt")); err != nil || string(b) != "synced-back" {
		t.Fatalf("expected synced-back in localDir, got %q err=%v", string(b), err)
	}

	// 3. Submit non-blocking job over agent API and poll until done.
	code, out := doJSON("POST", "/api/agent/v1/workers/dev-laptop/jobs", `{"cmd":"cat from_server.txt"}`)
	if code != 200 {
		t.Fatalf("POST job failed: %d %v", code, out)
	}
	jobObj := out["job"].(map[string]any)
	jobID := jobObj["id"].(string)

	var finalOut string
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		c2, o2 := doJSON("GET", "/api/agent/v1/workers/dev-laptop/jobs/"+jobID+"?offset=0", "")
		if c2 == 200 {
			j := o2["job"].(map[string]any)
			if j["status"] == "done" {
				finalOut, _ = j["output"].(string)
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	if strings.TrimSpace(finalOut) != "synced-back" {
		t.Fatalf("unexpected job output: %q", finalOut)
	}
}

func TestWorkersTokenEndpoint(t *testing.T) {
	app, _ := authDesktopApp(t)
	owner := sessionCookie(app, "owner")
	r := mustOK(t, gpuCall(t, app, "POST", "/api/workers/token", map[string]any{
		"name":      "MyLaptop",
		"worker_id": "pc-test01",
	}, owner), "issue worker token")
	tok, _ := r.body["token"].(string)
	if !strings.HasPrefix(tok, "arka_") {
		t.Fatalf("expected arka_ personal token, got %q (%s)", tok, r.raw)
	}
	if r.body["worker_id"] != "pc-test01" || r.body["owner"] != "owner" {
		t.Fatalf("unexpected token response: %s", r.raw)
	}
	unauth := gpuCall(t, app, "POST", "/api/workers/token", map[string]any{"name": "anon"}, nil)
	if unauth.code != 401 {
		t.Fatalf("expected 401 for unauthenticated token request, got %d (%s)", unauth.code, unauth.raw)
	}
}
