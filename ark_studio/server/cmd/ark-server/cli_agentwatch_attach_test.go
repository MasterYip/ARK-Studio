// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"bytes"
	"strings"
	"testing"
)

// D-0062: the watch prints one download line per attachment.
func TestPrintWatchItemAttachments(t *testing.T) {
	var out bytes.Buffer
	printWatchItem(&out, []byte(`{"kind":"comment","at":"x","summary":"ana commented on T-1: see","link":"/api/agent/v1/units/T-1/comments",
		"comment":{"id":3},"attachments":[{"id":4,"name":"axis.png","url":"/api/agent/v1/media/4/raw"}]}`), false)
	printWatchItem(&out, []byte(`{"kind":"message","at":"x","actor":"ana","message":{"id":2,"body":"look","reply":"/api/agent/v1/messages/2/reply"},
		"attachments":[{"id":1,"scope":"project","url":"/api/agent/v1/media/project/1/raw"}]}`), false)
	text := out.String()
	for _, want := range []string{"attachment: GET /api/agent/v1/media/4/raw  (axis.png)\n",
		"attachment: GET /api/agent/v1/media/project/1/raw\n"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in\n%s", want, text)
		}
	}
}
