// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLongHandoffIndexesMessagesAtExactOffsets(t *testing.T) {
	folder := t.TempDir()
	if err := os.Mkdir(filepath.Join(folder, "workspace"), 0700); err != nil {
		t.Fatal(err)
	}
	first := `{"type":"user","message":{"content":[{"type":"text","text":"early request α"}]}}` + "\n"
	middle := `{"type":"event_msg","payload":{"type":"agent_message","message":"middle decision β"}}` + "\n"
	last := `{"kind":"input","line":"› latest request γ"}` + "\n"
	giant := `{"type":"user","message":{"content":[{"type":"tool_result","content":"` + strings.Repeat("GUESS_NEVER_", 50000) + `"}]}}` + "\n"
	plainTool := `{"type":"user","message":{"content":[{"type":"tool_result","content":"ignored tool noise"}]}}` + "\n"
	notification := `{"type":"user","turnOrigin":"task_notification","message":{"content":"<task-notification>job complete" }}` + "\n"
	content := first + giant + middle + plainTool + giant + last + strings.Repeat(notification, 9)
	preview, err := storedHandoff(folder, strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{Folder: folder}
	for label, record := range map[string]string{"early request α": first, "middle decision β": middle, "latest request γ": last} {
		offset := strings.Index(content, record)
		if !strings.Contains(preview, label) || !strings.Contains(preview, fmt.Sprintf("[%d]", offset)) {
			t.Fatalf("missing %s at %d", label, offset)
		}
		p, err := HandoffPage(s, "fork", int64(offset))
		if err != nil || !strings.HasPrefix(strOr(p.Value("text")), record) {
			t.Fatalf("offset did not retrieve %s", label)
		}
	}
	if strings.Contains(preview, "GUESS_NEVER") || strings.Contains(preview, "ignored tool noise") || len(preview) > 2048 {
		t.Fatal("kickoff contains tool noise or is unbounded")
	}
	raw, err := os.ReadFile(filepath.Join(folder, "handoff-fork.txt"))
	if err != nil || string(raw) != content {
		t.Fatal("raw source changed", err)
	}
}
