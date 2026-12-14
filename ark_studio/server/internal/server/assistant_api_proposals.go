// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"errors"
	"fmt"
	"net/http"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
)

var (
	reChatProposal        = pyRe(`^/api/chat/proposals/([^/]+)$`, false)
	reChatProposalConfirm = pyRe(`^/api/chat/proposals/([^/]+)/confirm$`, false)
	reChatProposalCancel  = pyRe(`^/api/chat/proposals/([^/]+)/cancel$`, false)
)

func mapProposalErr(err error) error {
	switch {
	case errors.Is(err, chat.ErrProposalNotFound):
		return apiErr(404, "Action proposal not found.", "PROPOSAL_NOT_FOUND")
	case errors.Is(err, chat.ErrProposalForbidden):
		return apiErr(403, "You are not the owner of this action proposal.", "PROPOSAL_FORBIDDEN")
	case errors.Is(err, chat.ErrProposalExpired):
		return apiErr(410, "This action proposal has expired.", "PROPOSAL_EXPIRED")
	case errors.Is(err, chat.ErrProposalNotPending):
		return apiErr(409, "This action proposal has already been resolved.", "PROPOSAL_ALREADY_RESOLVED")
	default:
		return err
	}
}

func (c *reqCtx) requireProposalCaller() (string, error) {
	if c.app.Auth() != nil && c.actor() == "" {
		return "", apiErr(401, "Sign in with an ARK account to continue.", "AUTH_REQUIRED")
	}
	return c.actor(), nil
}

// chatProposalGet handles GET /api/chat/proposals/{id} (owner only).
func (c *reqCtx) chatProposalGet(m []string) error {
	caller, err := c.requireProposalCaller()
	if err != nil {
		return err
	}
	prop, err := c.app.Proposals.Get(m[1], caller)
	if err != nil {
		return mapProposalErr(err)
	}
	c.ok(pyjson.NewObject("proposal", prop.CardObject()))
	return nil
}

// chatProposalCancel handles POST /api/chat/proposals/{id}/cancel (owner only).
func (c *reqCtx) chatProposalCancel(m []string) error {
	caller, err := c.requireProposalCaller()
	if err != nil {
		return err
	}
	prop, err := c.app.Proposals.Cancel(m[1], caller)
	if err != nil {
		return mapProposalErr(err)
	}
	c.ok(pyjson.NewObject("proposal", prop.CardObject()))
	return nil
}

// chatProposalConfirm handles POST /api/chat/proposals/{id}/confirm.
// Verifies ownership and single-use pending state, then re-dispatches the
// staged API call through THIS request's live authenticated context so any
// permissions revoked after proposal creation fail immediately with 403.
func (c *reqCtx) chatProposalConfirm(m []string) error {
	caller, err := c.requireProposalCaller()
	if err != nil {
		return err
	}
	prop, err := c.app.Proposals.BeginExecute(m[1], caller)
	if err != nil {
		return mapProposalErr(err)
	}
	if prop.Kind == chat.ProposalKindShell {
		return c.confirmShellProposal(prop)
	}
	// Defense-in-depth: re-verify safety policy before execution.
	if routeSafetyTierWithBody(prop.Method, prop.Path, prop.Body) != Tier2Confirm {
		c.app.Proposals.AbortExecute(prop.ID)
		return apiErr(403, "Blocked by Assistant safety policy.", "FORBIDDEN_TIER3")
	}

	origHost := ""
	trustedLocal := false
	if c.r != nil {
		origHost = c.r.Host
		trustedLocal = c.trustedLocal()
	}
	actorLabel := "assistant:confirm:local"
	if caller != "" {
		actorLabel = "assistant:confirm:" + caller
	}

	// Re-verify caller still has read access to the target project (never silently
	// fall back to Demo or another project if the grant was revoked!).
	if prop.Project != "" && c.app.Auth() != nil {
		role, rerr := c.assistantRole(prop.Project)
		if rerr != nil {
			c.app.Proposals.AbortExecute(prop.ID)
			return rerr
		}
		if role == "" {
			c.app.Proposals.AbortExecute(prop.ID)
			return apiErr(403, "Project access has been revoked for this account.", "PROJECT_FORBIDDEN")
		}
	}

	statusCode, resObj, errMsg, errCode := c.dispatchAssistantInProcess(
		c.ctx, prop.Method, prop.Path, prop.Project, prop.Query, prop.Body,
		actorLabel, origHost, trustedLocal,
	)

	// If live authorization/capability check failed (401/403), do NOT mark executed.
	if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
		c.app.Proposals.AbortExecute(prop.ID)
		return apiErr(statusCode, errMsg, errCode)
	}

	summary := fmt.Sprintf("HTTP %d", statusCode)
	if statusCode >= 200 && statusCode < 300 {
		summary = fmt.Sprintf("Executed (%d)", statusCode)
	} else if errMsg != "" {
		summary = truncateRunes(errMsg, 200)
	}
	doneProp, err := c.app.Proposals.CompleteExecute(prop.ID, statusCode, resObj, summary)
	if err != nil {
		return mapProposalErr(err)
	}
	if statusCode >= 400 {
		c.sendJSON(statusCode, pyjson.NewObject(
			"ok", false,
			"proposal", doneProp.CardObject(),
			"result", resObj,
			"error", pyjson.NewObject("status", int64(statusCode), "message", errMsg, "code", errCode),
		), nil)
		return nil
	}
	c.ok(pyjson.NewObject("proposal", doneProp.CardObject(), "result", resObj))
	return nil
}
