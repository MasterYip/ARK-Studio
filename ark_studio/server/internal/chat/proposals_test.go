// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func TestProposalStoreLifecycleAndConcurrency(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	st := NewProposalStore()
	st.Now = func() time.Time { return now }

	p := st.Create(ActionProposal{
		User:        "alice",
		Project:     "prj_1",
		ProjectName: "Alpha",
		Method:      "delete",
		Path:        "/api/units/T-0001",
		Query:       map[string]string{"force": "1"},
		Body:        pyjson.NewObject("reason", "cleanup"),
		Preview:     pyjson.NewObject("method", "DELETE", "path", "/api/units/T-0001"),
		Summary:     "Delete T-0001",
	})
	if !strings.HasPrefix(p.ID, "ap_") || p.Status != ProposalStatusPending || p.Method != "DELETE" {
		t.Fatalf("unexpected created proposal: %+v", p)
	}
	if !p.ExpiresAt.Equal(now.Add(ProposalDefaultTTL)) {
		t.Fatalf("unexpected expires_at: %v", p.ExpiresAt)
	}

	// Owner can inspect; non-owner gets ErrProposalForbidden; unknown gets ErrProposalNotFound.
	if got, err := st.Get(p.ID, "alice"); err != nil || got.ID != p.ID {
		t.Fatalf("owner Get failed: got=%v err=%v", got, err)
	}
	if _, err := st.Get(p.ID, "bob"); !errors.Is(err, ErrProposalForbidden) {
		t.Fatalf("non-owner Get: want ErrProposalForbidden, got %v", err)
	}
	if _, err := st.Get("ap_missing", "alice"); !errors.Is(err, ErrProposalNotFound) {
		t.Fatalf("missing Get: want ErrProposalNotFound, got %v", err)
	}
	if _, err := st.BeginExecute(p.ID, "bob"); !errors.Is(err, ErrProposalForbidden) {
		t.Fatalf("non-owner BeginExecute: want ErrProposalForbidden, got %v", err)
	}

	// Concurrent BeginExecute: strictly one caller wins the atomic transition.
	var won atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := st.BeginExecute(p.ID, "alice"); err == nil {
				won.Add(1)
			}
		}()
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("expected exactly 1 BeginExecute winner, got %d", won.Load())
	}

	// AbortExecute returns executing -> pending (e.g. when live permission check returns 403).
	st.AbortExecute(p.ID)
	if got, err := st.Get(p.ID, "alice"); err != nil || got.Status != ProposalStatusPending {
		t.Fatalf("expected pending after AbortExecute, got %+v err=%v", got, err)
	}

	// CompleteExecute makes it strictly single-use.
	if _, err := st.BeginExecute(p.ID, "alice"); err != nil {
		t.Fatalf("second BeginExecute after AbortExecute failed: %v", err)
	}
	done, err := st.CompleteExecute(p.ID, 200, pyjson.NewObject("ok", true), "Executed (200)")
	if err != nil || done.Status != ProposalStatusExecuted || done.ResultStatus != 200 {
		t.Fatalf("CompleteExecute: done=%+v err=%v", done, err)
	}
	if _, err := st.BeginExecute(p.ID, "alice"); !errors.Is(err, ErrProposalNotPending) {
		t.Fatalf("double confirm: want ErrProposalNotPending, got %v", err)
	}
	if _, err := st.Cancel(p.ID, "alice"); !errors.Is(err, ErrProposalNotPending) {
		t.Fatalf("cancel after execute: want ErrProposalNotPending, got %v", err)
	}
}

func TestProposalStoreCancelAndTTL(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	st := NewProposalStore()
	st.Now = func() time.Time { return now }

	pCancel := st.Create(ActionProposal{User: "alice", Method: "POST", Path: "/api/gpu/jobs"})
	if _, err := st.Cancel(pCancel.ID, "bob"); !errors.Is(err, ErrProposalForbidden) {
		t.Fatalf("non-owner cancel: want ErrProposalForbidden, got %v", err)
	}
	cancelled, err := st.Cancel(pCancel.ID, "alice")
	if err != nil || cancelled.Status != ProposalStatusCancelled {
		t.Fatalf("owner cancel failed: %+v err=%v", cancelled, err)
	}
	if _, err := st.BeginExecute(pCancel.ID, "alice"); !errors.Is(err, ErrProposalNotPending) {
		t.Fatalf("confirm after cancel: want ErrProposalNotPending, got %v", err)
	}

	pTTL := st.Create(ActionProposal{User: "alice", Method: "POST", Path: "/api/gpu/jobs"})
	now = now.Add(ProposalDefaultTTL + time.Second)
	if _, err := st.BeginExecute(pTTL.ID, "alice"); !errors.Is(err, ErrProposalExpired) {
		t.Fatalf("expired confirm: want ErrProposalExpired, got %v", err)
	}
	got, err := st.Get(pTTL.ID, "alice")
	if err != nil || got.Status != ProposalStatusExpired {
		t.Fatalf("expired Get status = %+v err=%v", got, err)
	}
}

func TestDSHMultiUserDoesNotLeakServerAgentToken(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixture uses POSIX sh")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "fake_dsh.sh")
	body := "#!/bin/sh\necho \"ENV=$ARK_AGENT_TOKEN\"\ncat\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARK_AGENT_TOKEN", "env-secret-token-xyz")
	status := pyjson.NewObject("mode", "dsh", "label", "DeepSeek Harness", "command", script)

	// 1. Multi-user auth mode: NEVER leak AgentToken or ARK_AGENT_TOKEN to stdin or child env.
	multiEnv := &Env{
		Ctx:         context.Background(),
		ProjectName: "TeamProj",
		ProjectPath: dir,
		AgentToken:  "server-global-secret-123",
		MultiUser:   true,
	}
	res, err := multiEnv.runDSH("hello", status)
	if err != nil || res == nil {
		t.Fatalf("multi-user runDSH failed: res=%v err=%v", res, err)
	}
	out := pyjson.Str(res.Value("message"))
	if strings.Contains(out, "server-global-secret-123") || strings.Contains(out, "env-secret-token-xyz") || strings.Contains(out, "API token:") {
		t.Fatalf("multi-user dsh leaked server token in output:\n%s", out)
	}

	// 2. Local single-user mode: keeps backward-compatible token passing.
	localEnv := &Env{
		Ctx:         context.Background(),
		ProjectName: "LocalProj",
		ProjectPath: dir,
		AgentToken:  "local-token-456",
		MultiUser:   false,
	}
	resLocal, err := localEnv.runDSH("hello", status)
	if err != nil || resLocal == nil {
		t.Fatalf("local runDSH failed: res=%v err=%v", resLocal, err)
	}
	outLocal := pyjson.Str(resLocal.Value("message"))
	if !strings.Contains(outLocal, "API token: local-token-456") {
		t.Fatalf("local dsh missing expected token:\n%s", outLocal)
	}
}

type noopAPIBridge struct{}

func (noopAPIBridge) ListEndpoints(context.Context, string, string, string, bool) (*pyjson.Object, error) {
	return pyjson.NewObject("endpoints", []any{}), nil
}
func (noopAPIBridge) CallAPI(context.Context, APICallReq) (*pyjson.Object, bool, error) {
	return pyjson.NewObject("ok", true), false, nil
}
func (noopAPIBridge) RunShell(context.Context, ShellReq) (*pyjson.Object, bool, error) {
	return pyjson.NewObject("ok", true), false, nil
}

func TestSearchModeAndPluginChatNeverExposeAPITools(t *testing.T) {
	namesOf := func(specs []any) map[string]bool {
		m := map[string]bool{}
		for _, s := range specs {
			fn := s.(*pyjson.Object).Value("function").(*pyjson.Object)
			m[pyjson.Str(fn.Value("name"))] = true
		}
		return m
	}

	// Normal interactive Env with API bridge DOES expose ark_api_list, ark_api_call, and shortcuts.
	normal := (&Env{API: noopAPIBridge{}}).streamTools()
	normalNames := namesOf(normal)
	for _, want := range []string{"ark_api_list", "ark_api_call", "get_unit_comments", "reply_comment", "list_reviews", "get_review", "get_claim_checks", "get_gpu_status", "read_workspace_file", "search_workspace", "get_my_board"} {
		if !normalNames[want] {
			t.Errorf("interactive streamTools missing %q", want)
		}
	}

	// AI Search mode MUST NEVER expose ark_api_call / ark_api_list / write shortcuts even if API is non-nil.
	searchNames := namesOf((&Env{SearchMode: true, API: noopAPIBridge{}}).streamTools())
	for _, forbidden := range []string{"ark_api_list", "ark_api_call", "reply_comment", "create_unit", "update_unit", "link_units"} {
		if searchNames[forbidden] {
			t.Errorf("SearchMode leaked forbidden tool %q", forbidden)
		}
	}

	// Plugin Chat MUST NEVER expose ark_api_call / ark_api_list / shortcuts.
	pluginNames := namesOf(pluginToolSpecs())
	for _, forbidden := range []string{"ark_api_list", "ark_api_call", "reply_comment", "read_workspace_file", "get_my_board"} {
		if pluginNames[forbidden] {
			t.Errorf("PluginChat leaked forbidden tool %q", forbidden)
		}
	}
}
