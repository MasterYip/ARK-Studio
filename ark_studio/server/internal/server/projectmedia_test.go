// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// D-0062 (Go only, projectmedia.go): images of the project without a unit,
// and the attachments of the agent update feed and message objects.

import (
	"encoding/base64"
	"strconv"
	"strings"
	"testing"
)

const dotPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="

func TestProjectMediaPermissions(t *testing.T) {
	t.Parallel()
	app, teamID, _ := peopleApp(t) // ana: read on Team
	owner := asIn(app, "owner", teamID)
	ana := asIn(app, "ana", teamID)
	up := gpuCall(t, app, "POST", projectMediaUploadPath, map[string]any{"filename": "shot.png", "data": dotPNG}, owner)
	if up.code != 200 || up.body["scope"] != "project" || up.body["caption"] != "shot.png" {
		t.Fatalf("upload: %d %s", up.code, up.raw)
	}
	id := strconv.FormatInt(int64(up.body["id"].(float64)), 10)
	raw := up.body["raw_url"].(string)
	if raw != "/api/media/project/"+id+"/raw" || up.body["agent_url"] != "/api/agent/v1/media/project/"+id+"/raw" {
		t.Fatalf("urls %s", up.raw)
	}
	// A reader may read it but not upload.
	if r := gpuCall(t, app, "GET", raw, nil, ana); r.code != 200 || !strings.HasPrefix(r.raw, "\x89PNG") {
		t.Fatalf("reader download: %d", r.code)
	}
	if r := gpuCall(t, app, "POST", projectMediaUploadPath, map[string]any{"filename": "x.png", "data": dotPNG}, ana); r.code != 403 {
		t.Fatalf("reader upload: %d %s", r.code, r.raw)
	}
	// Someone without access to the project gets nothing.
	if r := gpuCall(t, app, "GET", raw, nil, asIn(app, "bob", teamID)); r.code == 200 {
		t.Fatalf("outsider download: %d", r.code)
	}
	if r := gpuCall(t, app, "GET", "/api/media/project/999/raw", nil, owner); r.code != 404 {
		t.Fatalf("unknown: %d", r.code)
	}
}

func TestProjectMediaLimits(t *testing.T) {
	t.Parallel()
	app := homeApp(t)
	homeCreate(t, app, "Limits", "")
	big := base64.StdEncoding.EncodeToString(make([]byte, 12*1024*1024+1))
	for _, c := range []struct {
		body map[string]any
		code int
	}{
		{map[string]any{"filename": "a.bmp", "data": dotPNG}, 400},
		{map[string]any{"filename": "a.png", "data": "!!"}, 400},
		{map[string]any{"filename": "a.png", "data": ""}, 400},
		{map[string]any{"filename": "a.png", "data": big}, 200}, // 12 MB+1 is below the 24 MB soft limit (T-0482)
	} {
		if r := gpuCall(t, app, "POST", projectMediaUploadPath, c.body, nil); r.code != c.code {
			t.Fatalf("%v: %d %s", c.body["filename"], r.code, r.raw)
		}
	}
	// Agents upload through their API.
	r := mustOK(t, gpuCall(t, app, "POST", agentProjectMediaUploadPath,
		map[string]any{"filename": "plot.webp", "data": dotPNG}, agentHeaders(app)), "agent upload")
	if r.body["kind"] != "image" || !strings.HasSuffix(r.body["url"].(string), ".webp") {
		t.Fatalf("agent upload %s", r.raw)
	}
	got := gpuCall(t, app, "GET", r.body["agent_url"].(string), nil, agentHeaders(app))
	if got.code != 200 {
		t.Fatalf("agent download: %d %s", got.code, got.raw)
	}
}

func TestAttachmentsInUpdatesAndMessages(t *testing.T) {
	t.Parallel()
	app := homeApp(t)
	homeCreate(t, app, "Attach", "")
	created := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units",
		map[string]any{"type": "task", "title": "Plot"}, agentHeaders(app)), "create")
	uid := created.body["unit"].(map[string]any)["uid"].(string)
	unitImg := mustOK(t, gpuCall(t, app, "POST", "/api/media/upload",
		map[string]any{"unit": uid, "filename": "curve.png", "data": dotPNG}, nil), "unit upload")
	unitID := strconv.FormatInt(int64(unitImg.body["id"].(float64)), 10)
	projImg := mustOK(t, gpuCall(t, app, "POST", projectMediaUploadPath,
		map[string]any{"filename": "screen.png", "data": dotPNG}, nil), "project upload")
	projID := strconv.FormatInt(int64(projImg.body["id"].(float64)), 10)

	cursor := updatesCall(t, app, "").body["cursor"].(string)
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+uid+"/comments",
		map[string]any{"body": "The axis is off: ![axis](media:" + unitID + ") and media:99999"}, nil), "comment")
	sent := mustOK(t, gpuCall(t, app, "POST", "/api/agent-messages",
		map[string]any{"body": "Like this: ![screen.png](/api/media/project/" + projID + "/raw)"}, nil), "message")
	att := sent.body["message"].(map[string]any)["attachments"].([]any)
	if len(att) != 1 || att[0].(map[string]any)["url"] != "/api/agent/v1/media/project/"+projID+"/raw" ||
		att[0].(map[string]any)["scope"] != "project" || att[0].(map[string]any)["name"] != "screen.png" {
		t.Fatalf("message attachments %s", sent.raw)
	}

	r := updatesCall(t, app, "?since="+cursor)
	items := r.body["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("items %s", r.raw)
	}
	comment := items[0].(map[string]any)["attachments"].([]any)
	if len(comment) != 1 { // media:99999 does not exist in the project
		t.Fatalf("comment attachments %v", comment)
	}
	a := comment[0].(map[string]any)
	if a["url"] != "/api/agent/v1/media/"+unitID+"/raw" || a["name"] != "axis" || a["scope"] != nil {
		t.Fatalf("comment attachment %v", a)
	}
	if m := items[1].(map[string]any)["attachments"].([]any); len(m) != 1 {
		t.Fatalf("message item attachments %v", items[1])
	}
	// The agent downloads both with its token.
	for _, it := range append(comment, att...) {
		if got := gpuCall(t, app, "GET", it.(map[string]any)["url"].(string), nil, agentHeaders(app)); got.code != 200 {
			t.Fatalf("download %v: %d %s", it, got.code, got.raw)
		}
	}
	// A message without images has no attachments key.
	plain := mustOK(t, gpuCall(t, app, "POST", "/api/agent-messages", map[string]any{"body": "no pictures"}, nil), "plain")
	if _, ok := plain.body["message"].(map[string]any)["attachments"]; ok {
		t.Fatalf("plain message %s", plain.raw)
	}
}
