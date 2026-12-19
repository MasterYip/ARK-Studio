// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
)

// accountExtrasFromBody applies the budget and the steer hold option
// (T-0733: hold a person's steers for the next turn) present in body to a.
func accountExtrasFromBody(a modelaccounts.Account, body *pyjson.Object) modelaccounts.Account {
	if b, present := parseBudgetFromBody(body); present {
		a.Budget = b
	}
	if v, ok := body.Get("steer_hold"); ok {
		if v == nil {
			a.SteerHold = nil // back to modelaccounts.SteerHoldDefault
		} else {
			hold := pyBoolArg(v)
			a.SteerHold = &hold
		}
	}
	return a
}

// sessionSteerHold resolves a session's steer hold option from its model
// account (wired into Sessions by configureSessions).
func (a *App) sessionSteerHold(accountID, harness string) (bool, bool) {
	d, err := a.modelAccountStore().Load(context.Background())
	if err != nil {
		return false, false
	}
	return d.SteerHoldFor(accountID, harness)
}
