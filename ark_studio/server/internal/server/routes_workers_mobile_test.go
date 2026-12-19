// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import "testing"

// A paired phone uses the account's own computers (list, jobs, sync) but cannot
// register itself as one.
func TestPhoneMayUseRemoteWorkersButNotRegisterOne(t *testing.T) {
	t.Parallel()
	cases := []struct {
		path, method string
		ok           bool
	}{
		{workersPath, "GET", true},
		{"/api/workers/w1/jobs", "GET", true},
		{"/api/workers/w1/jobs", "POST", true},
		{"/api/workers/w1/jobs/j1", "GET", true},
		{"/api/workers/w1/jobs/j1/kill", "POST", true},
		{"/api/workers/w1/sync", "POST", true},
		{workersTokenPath, "POST", false},
		{workersTokenPath, "GET", false},
	}
	for _, tc := range cases {
		if got := mobileDevicePathAllowed(tc.path, tc.method); got != tc.ok {
			t.Errorf("mobileDevicePathAllowed(%s %s) = %v, want %v", tc.method, tc.path, got, tc.ok)
		}
	}
}
