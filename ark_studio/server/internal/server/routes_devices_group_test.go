// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"errors"
	"reflect"
	"testing"

	"arkstudio/go/internal/remoteworker"
)

func TestIsOutsideAllowedRootsErr(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{nil, false},
		{errors.New("permission denied"), false},
		{errors.New("file not found"), false},
		{errors.New(`path "C:\\work\\ARK Studio" is outside device allowed roots`), true},
		{errors.New(`work_dir "/tmp/x" is outside allowed work_roots [/srv/a]`), true},
	}
	for _, tc := range cases {
		if got := isOutsideAllowedRootsErr(tc.err); got != tc.want {
			t.Fatalf("isOutsideAllowedRootsErr(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}

func TestOrderGroupedCandidates(t *testing.T) {
	gw := remoteworker.GroupedWorker{
		Members: []remoteworker.WorkerInfo{
			{ID: "pc-abc", Online: true, AllowExec: true, ReadOnly: true},
			{ID: "pc-abc-111111", Online: true, AllowExec: true, ReadOnly: false},
			{ID: "pc-abc-222222", Online: false, AllowExec: true, ReadOnly: false},
			{ID: "pc-abc-333333", Online: true, AllowExec: false, ReadOnly: false},
		},
	}
	readCandidates := orderGroupedCandidates(gw, "pc-abc", func(m remoteworker.WorkerInfo) bool {
		return m.Online
	})
	wantRead := []string{"pc-abc", "pc-abc-111111", "pc-abc-333333"}
	if !reflect.DeepEqual(readCandidates, wantRead) {
		t.Fatalf("readCandidates = %v, want %v", readCandidates, wantRead)
	}
	writeCandidates := orderGroupedCandidates(gw, "pc-abc", func(m remoteworker.WorkerInfo) bool {
		return m.Online && !m.ReadOnly
	})
	wantWrite := []string{"pc-abc-111111", "pc-abc-333333"}
	if !reflect.DeepEqual(writeCandidates, wantWrite) {
		t.Fatalf("writeCandidates = %v, want %v", writeCandidates, wantWrite)
	}
	execCandidates := orderGroupedCandidates(gw, "pc-abc", func(m remoteworker.WorkerInfo) bool {
		return m.Online && m.AllowExec
	})
	wantExec := []string{"pc-abc", "pc-abc-111111"}
	if !reflect.DeepEqual(execCandidates, wantExec) {
		t.Fatalf("execCandidates = %v, want %v", execCandidates, wantExec)
	}
}
