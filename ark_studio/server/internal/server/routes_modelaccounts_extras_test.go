// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
)

// T-0733: steer_hold in an account body sets, clears (null) or keeps the option.
func TestAccountFromBodySteerHold(t *testing.T) {
	a := accountFromBody(modelaccounts.Account{Label: "A"}, pyjson.NewObject("steer_hold", true))
	if a.SteerHold == nil || !*a.SteerHold || !a.HoldSteers() {
		t.Fatalf("steer_hold=true, got %v", a.SteerHold)
	}
	if kept := accountFromBody(a, pyjson.NewObject("label", "B")); kept.SteerHold == nil || !*kept.SteerHold || kept.Label != "B" {
		t.Fatal("a body without steer_hold keeps it")
	}
	if off := accountFromBody(a, pyjson.NewObject("steer_hold", false)); off.SteerHold == nil || *off.SteerHold {
		t.Fatal("steer_hold=false")
	}
	if reset := accountFromBody(a, pyjson.NewObject("steer_hold", nil)); reset.SteerHold != nil || reset.HoldSteers() != modelaccounts.SteerHoldDefault {
		t.Fatal("steer_hold=null returns to the default")
	}
}
