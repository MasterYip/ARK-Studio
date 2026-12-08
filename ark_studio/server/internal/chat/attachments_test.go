// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestParseAttachmentsAndBuildMultimodalContent(t *testing.T) {
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	txtBytes := []byte("hello world\nline 2")
	raw := []any{
		pyjson.NewObject(
			"name", "../secret/clip.png",
			"mime", "image/png",
			"data_base64", base64.StdEncoding.EncodeToString(pngBytes),
			"raw_url", "/api/media/42/raw",
		),
		pyjson.NewObject(
			"name", "notes.md",
			"mime", "text/markdown",
			"data_base64", base64.StdEncoding.EncodeToString(txtBytes),
		),
	}
	atts, err := ParseAttachments(raw)
	if err != nil {
		t.Fatalf("ParseAttachments: %v", err)
	}
	if len(atts) != 2 {
		t.Fatalf("expected 2 attachments, got %d", len(atts))
	}
	// Path traversal in filename must be stripped to basename.
	if atts[0].Name != "clip.png" || atts[0].Kind != "image" || atts[0].RawURL != "/api/media/42/raw" {
		t.Fatalf("unexpected image attachment: %+v", atts[0])
	}
	if atts[1].Name != "notes.md" || atts[1].Kind != "file" || !strings.Contains(atts[1].Text, "hello world") {
		t.Fatalf("unexpected file attachment: %+v", atts[1])
	}

	// Vision-enabled payload produces OpenAI multimodal content array.
	mm := BuildUserMessageContent("Analyze both", atts, true)
	parts, ok := mm.([]any)
	if !ok || len(parts) != 2 {
		t.Fatalf("expected 2 multimodal parts, got %T %+v", mm, mm)
	}
	p0 := parts[0].(*pyjson.Object)
	p1 := parts[1].(*pyjson.Object)
	if p0.Value("type") != "text" || !strings.Contains(pyjson.Str(p0.Value("text")), "hello world") {
		t.Fatalf("unexpected text part: %s", string(pyjson.Dumps(p0)))
	}
	if p1.Value("type") != "image_url" {
		t.Fatalf("unexpected image part: %s", string(pyjson.Dumps(p1)))
	}

	// Text-only fallback produces a plain string mentioning the image & file text.
	plain, ok := BuildUserMessageContent("Analyze both", atts, false).(string)
	if !ok || !strings.Contains(plain, "clip.png") || !strings.Contains(plain, "hello world") {
		t.Fatalf("unexpected fallback plain text: %q", plain)
	}

	// Unsafe raw_url must be dropped from persisted metadata.
	badRaw := []any{pyjson.NewObject("name", "a.png", "mime", "image/png", "data_base64", base64.StdEncoding.EncodeToString(pngBytes), "raw_url", "javascript:alert(1)")}
	badAtts, err := ParseAttachments(badRaw)
	if err != nil {
		t.Fatalf("ParseAttachments bad url: %v", err)
	}
	if badAtts[0].RawURL != "" {
		t.Fatalf("expected unsafe raw_url to be stripped, got %q", badAtts[0].RawURL)
	}
}

func TestStreamMultimodalVisionFallbackToTextOnlyModel(t *testing.T) {
	var seenContents []any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		msgs, _ := body["messages"].([]any)
		last := msgs[len(msgs)-1].(map[string]any)
		seenContents = append(seenContents, last["content"])
		if len(seenContents) == 1 {
			// Simulate text-only endpoint rejecting OpenAI image_url array.
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"message":"unknown variant ` + "`image_url`" + `, expected a string"}}`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Fallback OK\"},\"finish_reason\":null}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	env, _ := pluginEnv(t, srv.URL)
	env.Attachments = []Attachment{
		{Name: "shot.png", MIME: "image/png", Kind: "image", Size: 8, DataBase64: base64.StdEncoding.EncodeToString([]byte("fakepng!"))},
	}
	res, err := env.Stream("What is in this screenshot?", func(*pyjson.Object) {})
	if err != nil {
		t.Fatalf("Stream with fallback failed: %v", err)
	}
	if len(seenContents) != 2 {
		t.Fatalf("expected 2 attempts (multimodal -> text fallback), got %d", len(seenContents))
	}
	if _, isArr := seenContents[0].([]any); !isArr {
		t.Fatalf("first attempt should send multimodal array, got %T", seenContents[0])
	}
	if s, isStr := seenContents[1].(string); !isStr || !strings.Contains(s, "shot.png") {
		t.Fatalf("second attempt should send plain text fallback, got %T %v", seenContents[1], seenContents[1])
	}
	if pyjson.Str(res.Value("message")) != "Fallback OK" {
		t.Fatalf("unexpected answer: %v", res.Value("message"))
	}
}
