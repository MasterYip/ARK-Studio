// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// T-0733 (D-0600): an account can hold a person's steers for the next turn
// instead of writing them into the running turn (Account.SteerHold).  The
// person's "Send now" still writes at once.

// SteerHoldDefault is the hold setting of an account that never chose one.
// Pending user decision D-0601: flip this one constant to change the default.
const SteerHoldDefault = false

// HoldSteers reports whether a's sessions hold a person's steers for the
// next turn.
func (a Account) HoldSteers() bool {
	if a.SteerHold != nil {
		return *a.SteerHold
	}
	return SteerHoldDefault
}

// SteerHoldFor is the hold setting of the account id names for harness
// ("" or "server": the harness's host account, the server's own sign-in).
// ok is false when no such account exists.
func (d Data) SteerHoldFor(id, harness string) (hold, ok bool) {
	for _, a := range d.Accounts {
		if a.ID == id && id != "" {
			return a.HoldSteers(), true
		}
	}
	if id != "" && id != "server" {
		return false, false
	}
	for _, a := range d.Accounts {
		if a.Host && a.Harness == harness {
			return a.HoldSteers(), true
		}
	}
	return false, false
}
