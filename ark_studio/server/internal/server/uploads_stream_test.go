// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// T-0482: streaming uploads for large delivery files and the soft-limit
// confirmation.

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
)

func uploadLimitsEnv(t *testing.T, soft, hard string) {
	t.Helper()
	oldSoft, hadSoft := os.LookupEnv("ARK_UPLOAD_SOFT_MB")
	oldHard, hadHard := os.LookupEnv("ARK_UPLOAD_HARD_MB")
	t.Cleanup(func() {
		if hadSoft {
			os.Setenv("ARK_UPLOAD_SOFT_MB", oldSoft)
		} else {
			os.Unsetenv("ARK_UPLOAD_SOFT_MB")
		}
		if hadHard {
			os.Setenv("ARK_UPLOAD_HARD_MB", oldHard)
		} else {
			os.Unsetenv("ARK_UPLOAD_HARD_MB")
		}
	})
	if soft == "" {
		os.Unsetenv("ARK_UPLOAD_SOFT_MB")
	} else {
		os.Setenv("ARK_UPLOAD_SOFT_MB", soft)
	}
	if hard == "" {
		os.Unsetenv("ARK_UPLOAD_HARD_MB")
	} else {
		os.Setenv("ARK_UPLOAD_HARD_MB", hard)
	}
}

func streamCall(t *testing.T, app *App, path string, fields map[string]string, filename string, data []byte, headers map[string]string) gpuReply {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if filename != "" {
		fw, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", path, &buf)
	r.Host = "127.0.0.1:8765"
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Header.Set("Content-Length", strconv.Itoa(buf.Len()))
	r.Header.Set("Origin", "http://127.0.0.1:8765")
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	out := gpuReply{code: w.Code, raw: w.Body.String()}
	_ = json.Unmarshal(w.Body.Bytes(), &out.body)
	return out
}

func TestUploadSoftLimitNeedsConfirmation(t *testing.T) {
	app := homeApp(t)
	homeCreate(t, app, "Uploads", "")
	uploadLimitsEnv(t, "1", "8") // MB, keeps the test small
	created := mustOK(t, gpuCall(t, app, "POST", "/api/units",
		map[string]any{"type": "task", "title": "Clip delivery"}, nil), "create unit")
	uid := created.body["unit"].(map[string]any)["uid"].(string)
	payload := make([]byte, 2*1024*1024)
	r := streamCall(t, app, mediaUploadStreamPath, map[string]string{"unit": uid, "caption": "clip"}, "clip.mp4", payload, nil)
	if r.code != 413 || r.errCode() != "UPLOAD_CONFIRM_REQUIRED" {
		t.Fatalf("without confirmation: %d %s", r.code, r.raw)
	}
	r = streamCall(t, app, mediaUploadStreamPath, map[string]string{"unit": uid, "caption": "clip", "confirm": "1"}, "clip.mp4", payload, nil)
	if r.code != 200 {
		t.Fatalf("with confirmation: %d %s", r.code, r.raw)
	}
	if r.body["kind"] != "video" {
		t.Fatalf("kind %s", r.raw)
	}
	r = streamCall(t, app, mediaUploadStreamPath, map[string]string{"unit": uid, "confirm": "1"}, "big.mp4", make([]byte, 9*1024*1024), nil)
	if r.code != 413 || r.errCode() != "UPLOAD_TOO_LARGE" {
		t.Fatalf("over hard cap: %d %s", r.code, r.raw)
	}
}

func TestUploadLimitsDefaultAndOverride(t *testing.T) {
	uploadLimitsEnv(t, "", "")
	soft, hard := uploadLimits()
	if soft != 24<<20 || hard != 2048<<20 {
		t.Fatalf("defaults %d %d", soft, hard)
	}
	uploadLimitsEnv(t, "8", "64")
	soft, hard = uploadLimits()
	if soft != 8<<20 || hard != 64<<20 {
		t.Fatalf("override %d %d", soft, hard)
	}
}

func octetCall(t *testing.T, app *App, path string, data []byte, headers map[string]string) gpuReply {
	t.Helper()
	r := httptest.NewRequest("POST", path, bytes.NewReader(data))
	r.Host = "127.0.0.1:8765"
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Content-Type", "application/octet-stream")
	r.Header.Set("Content-Length", strconv.Itoa(len(data)))
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	out := gpuReply{code: w.Code, raw: w.Body.String()}
	_ = json.Unmarshal(w.Body.Bytes(), &out.body)
	return out
}

func TestAgentStreamUploadConfirmation(t *testing.T) {
	app := homeApp(t)
	homeCreate(t, app, "AgentUpload", "")
	created := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units",
		map[string]any{"type": "task", "title": "Deliver"}, agentHeaders(app)), "create")
	uid := created.body["unit"].(map[string]any)["uid"].(string)
	uploadLimitsEnv(t, "1", "8")
	payload := make([]byte, 2*1024*1024)
	base := agentHeaders(app)
	base["X-ARK-Filename"] = "talk.pptx"
	base["X-ARK-Unit"] = uid
	r := octetCall(t, app, agentMediaUploadStream, payload, base)
	if r.code != 413 || r.errCode() != "UPLOAD_CONFIRM_REQUIRED" {
		t.Fatalf("agent without confirmation: %d %s", r.code, r.raw)
	}
	base["X-ARK-Confirm-Large"] = "1"
	r = octetCall(t, app, agentMediaUploadStream, payload, base)
	if r.code != 200 || r.body["kind"] != "document" {
		t.Fatalf("agent with confirmation: %d %s", r.code, r.raw)
	}
}

func TestUploadDefaultSoftLimitAbove24MB(t *testing.T) {
	app := homeApp(t)
	homeCreate(t, app, "DefaultLimit", "")
	created := mustOK(t, gpuCall(t, app, "POST", "/api/units",
		map[string]any{"type": "task", "title": "Large image"}, nil), "create unit")
	uid := created.body["unit"].(map[string]any)["uid"].(string)
	uploadLimitsEnv(t, "", "64") // default soft 24 MB, test hard 64 MB
	payload := make([]byte, 30*1024*1024)
	r := streamCall(t, app, mediaUploadStreamPath, map[string]string{"unit": uid}, "board.png", payload, nil)
	if r.code != 413 || r.errCode() != "UPLOAD_CONFIRM_REQUIRED" {
		t.Fatalf("30 MB without confirmation: %d %s", r.code, r.raw)
	}
	r = streamCall(t, app, mediaUploadStreamPath, map[string]string{"unit": uid, "confirm": "1"}, "board.png", payload, nil)
	if r.code != 200 || r.body["kind"] != "image" {
		t.Fatalf("30 MB with confirmation: %d %s", r.code, r.raw)
	}
}
