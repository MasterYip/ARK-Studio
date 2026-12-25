// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/setup"
)

func mediaReq(app *App, method, target string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	r.Host = "127.0.0.1:8765"
	r.RemoteAddr = "127.0.0.1:50000"
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	return w
}

func makeTestPNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.SetNRGBA(x, y, color.NRGBA{40, 120, 220, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// makeTestMP4 writes a real tiny H.264 faststart MP4 when ffmpeg is available,
// or deterministic fake MP4 bytes otherwise (returning realVideo=true if real).
func makeTestMP4(t *testing.T, path string) ([]byte, bool) {
	t.Helper()
	if VideoPosters() {
		cmd := exec.Command(ffmpegPath,
			"-hide_banner", "-loglevel", "error", "-y",
			"-f", "lavfi", "-i", "color=c=blue:s=64x64:r=10:d=0.5",
			"-c:v", "libx264", "-pix_fmt", "yuv420p", "-movflags", "+faststart",
			path,
		)
		if out, err := cmd.CombinedOutput(); err == nil {
			raw, err := os.ReadFile(path)
			if err == nil && len(raw) > 32 {
				return raw, true
			}
		} else {
			t.Logf("ffmpeg unavailable for test mp4 (%v: %s), falling back to stub bytes", err, string(out))
		}
	}
	stub := bytes.Repeat([]byte("0123456789abcdef"), 16)
	if err := os.WriteFile(path, stub, 0o644); err != nil {
		t.Fatal(err)
	}
	return stub, false
}

func saveTaskSpaceLayer(t *testing.T, projectPath, user, resID, kind string, details map[string]any, dir string, confirm bool) {
	t.Helper()
	env := &setup.Env{Project: projectPath, DefaultOwner: user}
	v := setup.NewViewer(setup.Viewer{
		User: user, Admin: true, CanWrite: true,
		HostID: setup.MachineFingerprint(), HostSource: "server",
	})
	det := pyjson.NewObject()
	for k, val := range details {
		det.Set(k, val)
	}
	raw := pyjson.NewObject("resources", []any{
		pyjson.NewObject("id", resID, "kind", kind, "name", resID, "details", det, "path_or_ref", dir),
	})
	setup.Lock()
	defer setup.Unlock()
	res, err := env.SaveLayer(raw, v, "user", "agent:"+user, true, "server")
	if err != nil {
		t.Fatalf("save setup layer: %v", err)
	}
	if confirm {
		digest, _ := res.Value("digest").(string)
		if _, err := env.ConfirmLayer(v, "user", "human:"+user, digest, "confirmed in test"); err != nil {
			t.Fatalf("confirm setup layer: %v", err)
		}
	}
}

func createTestUnit(t *testing.T, app *App) string {
	t.Helper()
	r := gpuCall(t, app, "POST", "/api/units", map[string]any{"kind": "finding", "title": "Media host"}, nil)
	if r.code != 200 {
		t.Fatalf("create unit: %d %s", r.code, r.raw)
	}
	unit, _ := r.body["unit"].(map[string]any)
	uid, _ := unit["uid"].(string)
	if uid == "" {
		t.Fatalf("missing uid: %s", r.raw)
	}
	return uid
}

func attachMedia(t *testing.T, app *App, uid, url, kind string) int64 {
	t.Helper()
	r := gpuCall(t, app, "POST", "/api/media", map[string]any{"unit": uid, "url": url, "kind": kind}, nil)
	if r.code != 200 {
		t.Fatalf("attach media %s: %d %s", url, r.code, r.raw)
	}
	id, _ := r.body["id"].(float64)
	if id <= 0 {
		t.Fatalf("invalid media id: %s", r.raw)
	}
	return int64(id)
}

func TestMediaTaskSpaceConfirmedRawRangeAndThumb(t *testing.T) {
	app, projPath := localGPUApp(t)
	uid := createTestUnit(t, app)

	base := t.TempDir()
	tsDir := filepath.Join(base, "taskspace")
	artifactsDir := filepath.Join(tsDir, "run-01", "artifacts")
	if err := os.MkdirAll(artifactsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	saveTaskSpaceLayer(t, projPath, "local", "main-ts", "task_space",
		map[string]any{"kind": "ark", "access": "read-write"}, tsDir, true)

	mp4Path := filepath.Join(artifactsDir, "demo.mp4")
	mp4Bytes, realVideo := makeTestMP4(t, mp4Path)
	mp4ID := attachMedia(t, app, uid, mp4Path, "video")

	// 1. GET full video -> 200 with full bytes.
	full := mediaReq(app, "GET", fmt.Sprintf("/api/media/%d/raw", mp4ID), nil)
	if full.Code != 200 {
		t.Fatalf("GET confirmed task_space mp4 = %d %s, want 200", full.Code, full.Body.String())
	}
	if ct := full.Header().Get("Content-Type"); !strings.HasPrefix(ct, "video/mp4") {
		t.Errorf("Content-Type = %q, want video/mp4", ct)
	}
	if !bytes.Equal(full.Body.Bytes(), mp4Bytes) {
		t.Errorf("body length = %d, want %d", full.Body.Len(), len(mp4Bytes))
	}

	// 2. HEAD -> 200 with Content-Length and empty body (used by frontend error probe).
	head := mediaReq(app, "HEAD", fmt.Sprintf("/api/media/%d/raw", mp4ID), nil)
	if head.Code != 200 || head.Body.Len() != 0 {
		t.Fatalf("HEAD confirmed task_space mp4 = %d len=%d, want 200 empty body", head.Code, head.Body.Len())
	}

	// 3. Range streaming -> 206 Partial Content.
	part := mediaReq(app, "GET", fmt.Sprintf("/api/media/%d/raw", mp4ID), map[string]string{"Range": "bytes=0-15"})
	if part.Code != 206 {
		t.Fatalf("Range GET = %d %s, want 206", part.Code, part.Body.String())
	}
	wantRange := fmt.Sprintf("bytes 0-15/%d", len(mp4Bytes))
	if got := part.Header().Get("Content-Range"); got != wantRange {
		t.Errorf("Content-Range = %q, want %q", got, wantRange)
	}
	if !bytes.Equal(part.Body.Bytes(), mp4Bytes[:16]) {
		t.Errorf("Range body mismatch")
	}

	// 4. Thumbnail via resolveMediaURL: PNG always returns JPEG, and real MP4 returns video poster when ffmpeg works.
	pngPath := filepath.Join(artifactsDir, "frame.png")
	makeTestPNG(t, pngPath)
	pngID := attachMedia(t, app, uid, pngPath, "image")
	pngThumb := mediaReq(app, "GET", fmt.Sprintf("/api/media/%d/thumb", pngID), nil)
	if pngThumb.Code != 200 {
		t.Fatalf("GET confirmed task_space png thumb = %d %s, want 200", pngThumb.Code, pngThumb.Body.String())
	}
	if _, err := jpeg.Decode(bytes.NewReader(pngThumb.Body.Bytes())); err != nil {
		t.Fatalf("decode png thumb jpeg: %v", err)
	}
	if realVideo {
		vidThumb := mediaReq(app, "GET", fmt.Sprintf("/api/media/%d/thumb", mp4ID), nil)
		if vidThumb.Code != 200 {
			t.Fatalf("GET confirmed task_space video thumb = %d %s, want 200", vidThumb.Code, vidThumb.Body.String())
		}
		if _, err := jpeg.Decode(bytes.NewReader(vidThumb.Body.Bytes())); err != nil {
			t.Fatalf("decode video thumb jpeg: %v", err)
		}
	}

	// 5. Missing file inside confirmed task_space -> 404 on GET and HEAD.
	missingID := attachMedia(t, app, uid, filepath.Join(artifactsDir, "missing.mp4"), "video")
	if got := mediaReq(app, "GET", fmt.Sprintf("/api/media/%d/raw", missingID), nil); got.Code != 404 {
		t.Errorf("missing file GET = %d, want 404", got.Code)
	}
	if got := mediaReq(app, "HEAD", fmt.Sprintf("/api/media/%d/raw", missingID), nil); got.Code != 404 {
		t.Errorf("missing file HEAD = %d, want 404", got.Code)
	}
}

func TestMediaTaskSpaceSecurityBoundaries(t *testing.T) {
	app, projPath := localGPUApp(t)
	uid := createTestUnit(t, app)

	base := t.TempDir()
	confirmedTS := filepath.Join(base, "confirmed-ts")
	unconfirmedTS := filepath.Join(base, "unconfirmed-ts")
	siblingEvil := filepath.Join(base, "confirmed-ts-evil")
	outsideDir := filepath.Join(base, "outside")
	for _, d := range []string{confirmedTS, unconfirmedTS, siblingEvil, outsideDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Confirmed task_space for user "local"; proposed (unconfirmed) task_space for user "draftuser".
	saveTaskSpaceLayer(t, projPath, "local", "ok-ts", "task_space",
		map[string]any{"kind": "ark", "access": "read-write"}, confirmedTS, true)
	saveTaskSpaceLayer(t, projPath, "draftuser", "pending-ts", "task_space",
		map[string]any{"kind": "ark", "access": "read-write"}, unconfirmedTS, false)

	unconfirmedFile := filepath.Join(unconfirmedTS, "clip.mp4")
	outsideFile := filepath.Join(outsideDir, "secret.mp4")
	siblingFile := filepath.Join(siblingEvil, "evil.mp4")
	for _, f := range []string{unconfirmedFile, outsideFile, siblingFile} {
		if err := os.WriteFile(f, []byte("secret-bytes"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	symlinkFile := filepath.Join(confirmedTS, "escape.mp4")
	if err := os.Symlink(outsideFile, symlinkFile); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	symlinkDir := filepath.Join(confirmedTS, "dir-escape")
	if err := os.Symlink(outsideDir, symlinkDir); err != nil {
		t.Fatal(err)
	}
	traversalPath := filepath.Join(confirmedTS, "sub", "..", "..", "outside", "secret.mp4")

	cases := []struct {
		name string
		url  string
	}{
		{"unconfirmed_setup_taskspace", unconfirmedFile},
		{"dotdot_traversal", traversalPath},
		{"symlink_file_escape", symlinkFile},
		{"symlink_dir_escape", filepath.Join(symlinkDir, "secret.mp4")},
		{"prefix_sibling_dir", siblingFile},
		{"arbitrary_outside_path", outsideFile},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := attachMedia(t, app, uid, tc.url, "video")
			if r := mediaReq(app, "GET", fmt.Sprintf("/api/media/%d/raw", id), nil); r.Code != 403 {
				t.Errorf("GET raw (%s) = %d %s, want 403", tc.name, r.Code, r.Body.String())
			}
			if r := mediaReq(app, "HEAD", fmt.Sprintf("/api/media/%d/raw", id), nil); r.Code != 403 {
				t.Errorf("HEAD raw (%s) = %d, want 403", tc.name, r.Code)
			}
			if r := mediaReq(app, "GET", fmt.Sprintf("/api/media/%d/thumb", id), nil); r.Code != 403 {
				t.Errorf("GET thumb (%s) = %d %s, want 403", tc.name, r.Code, r.Body.String())
			}
		})
	}
}

func TestAgentMediaAttachGuardrail(t *testing.T) {
	app, projPath := localGPUApp(t)
	uid := createTestUnit(t, app)
	agentAuth := map[string]string{"Authorization": "Bearer " + app.AgentToken()}

	base := t.TempDir()
	confirmedTS := filepath.Join(base, "confirmed-ts")
	outsideDir := filepath.Join(base, "outside")
	for _, d := range []string{confirmedTS, outsideDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	saveTaskSpaceLayer(t, projPath, "local", "ok-ts", "task_space",
		map[string]any{"kind": "ark", "access": "read-write"}, confirmedTS, true)

	// 1. Outside local absolute path -> 200 backwards-compatible, WITH actionable warnings.
	outsideClip := filepath.Join(outsideDir, "unserved.mp4")
	rOut := gpuCall(t, app, "POST", "/api/agent/v1/media", map[string]any{
		"unit": uid, "url": outsideClip, "kind": "video", "caption": "outside",
	}, agentAuth)
	if rOut.code != 200 || rOut.body["id"] == nil {
		t.Fatalf("attach outside media: %d %s", rOut.code, rOut.raw)
	}
	warns, ok := rOut.body["warnings"].([]any)
	if !ok || len(warns) == 0 {
		t.Fatalf("expected warnings for outside local path, got: %s", rOut.raw)
	}
	warnText := fmt.Sprint(warns[0])
	if !strings.Contains(warnText, "/api/media/upload") || !strings.Contains(warnText, "task_space") {
		t.Errorf("warning should guide upload or task_space confirmation, got: %q", warnText)
	}

	// 2. Traversal escaping confirmed task_space -> also warns.
	rTrav := gpuCall(t, app, "POST", "/api/agent/v1/media", map[string]any{
		"unit": uid, "url": filepath.Join(confirmedTS, "..", "outside", "unserved.mp4"), "kind": "video",
	}, agentAuth)
	if rTrav.code != 200 || rTrav.body["warnings"] == nil {
		t.Fatalf("expected warnings for traversal path, got: %d %s", rTrav.code, rTrav.raw)
	}

	// 3. Confirmed task_space path -> 200, NO warnings.
	rConfirmed := gpuCall(t, app, "POST", "/api/agent/v1/media", map[string]any{
		"unit": uid, "url": filepath.Join(confirmedTS, "demo.mp4"), "kind": "video",
	}, agentAuth)
	if rConfirmed.code != 200 || rConfirmed.body["warnings"] != nil {
		t.Fatalf("confirmed task_space attach should have no warnings: %d %s", rConfirmed.code, rConfirmed.raw)
	}

	// 4. Project-relative path & HTTPS URL -> 200, NO warnings.
	for _, url := range []string{"assets/files/local.mp4", "https://example.com/demo.mp4"} {
		r := gpuCall(t, app, "POST", "/api/agent/v1/media", map[string]any{
			"unit": uid, "url": url, "kind": "video",
		}, agentAuth)
		if r.code != 200 || r.body["warnings"] != nil {
			t.Fatalf("attach %q should have no warnings: %d %s", url, r.code, r.raw)
		}
	}
}
