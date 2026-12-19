// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

import (
	"encoding/json"
	"testing"
)

// T-0733: the steer hold option of an account (nil = SteerHoldDefault), and
// the host account standing in for sessions without an explicit account.
func TestSteerHoldFor(t *testing.T) {
	yes, no := true, false
	d := Data{Accounts: []Account{
		{ID: "ma_a", Harness: HarnessClaude, SteerHold: &yes},
		{ID: "ma_b", Harness: HarnessClaude},
		{ID: "ma_host", Harness: HarnessClaude, Host: true, SteerHold: &no},
	}}
	cases := []struct {
		id         string
		hold, okay bool
	}{{"ma_a", true, true}, {"ma_b", SteerHoldDefault, true}, {"", false, true}, {"server", false, true}, {"ma_gone", false, false}}
	for _, c := range cases {
		if hold, ok := d.SteerHoldFor(c.id, HarnessClaude); hold != c.hold || ok != c.okay {
			t.Fatalf("%q: got %v %v, want %v %v", c.id, hold, ok, c.hold, c.okay)
		}
	}
	if _, ok := d.SteerHoldFor("", "codex"); ok {
		t.Fatal("no host account for codex")
	}
	b, _ := json.Marshal(d.Accounts[1])
	var back Account
	if err := json.Unmarshal(b, &back); err != nil || back.SteerHold != nil || back.Public().Value("steer_hold") != SteerHoldDefault {
		t.Fatalf("unset stays unset, public shows the default: %s", b)
	}
}
