// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Hard human-confirmation gate for roadmap changes (T-0866): only a real
// human surface (browser/local-window session or a non-read-only paired
// mobile device) may accept or apply a roadmap proposal.  Agent tokens, task
// read tokens, MCP synthetic tokens, Assistant in-process dispatch and plain
// loopback scripts are all refused.

const (
	codeHumanConfirmRequired = "HUMAN_CONFIRM_REQUIRED"
	codeRoadmapUseAcceptCard = "ROADMAP_USE_ACCEPT_CARD"
	codeRoadmapSuperseded    = "ROADMAP_SUPERSEDED"
	codeRoadmapReviewClosed  = "ROADMAP_REVIEW_CLOSED"
	codeRoadmapUnitMismatch  = "ROADMAP_UNIT_MISMATCH"
)

// requireHumanRoadmapConfirm refuses every non-human caller.  It is called at
// the top of acceptRoadmapProposal and applyRoadmapProposal (and forwarding
// through the agent schedule route rejects earlier).
func (c *reqCtx) requireHumanRoadmapConfirm() error {
	if c == nil {
		return apiErr(403, "Roadmap changes must be accepted by a person in ARK (Map > Roadmap).", codeHumanConfirmRequired)
	}
	// Any in-process Assistant API dispatch (ark_api_call or confirming a
	// generic chat proposal) is never a human confirmation, even when it
	// carries the user's live session.
	if c.assistantDispatch != nil {
		return apiErr(403, "Roadmap changes must be accepted by a person on Map > Roadmap; the Assistant cannot accept them.", codeHumanConfirmRequired)
	}
	agentTok := ""
	readTok := ""
	if c.r != nil {
		agentTok = c.agentToken()
		readTok = c.readToken()
	}
	if c.token != nil || agentTok != "" || readTok != "" || c.task != nil {
		return apiErr(403, "Agent and task tokens cannot accept roadmap changes; a person must accept them on Map > Roadmap.", "AGENT_TOKEN_FORBIDDEN")
	}
	if c.session != nil {
		return nil
	}
	if c.mobileSession != nil {
		if c.mobileSession.Permission == "read_only" {
			return apiErr(403, "This paired device is read-only and cannot accept roadmap changes.", codeHumanConfirmRequired)
		}
		return nil
	}
	// Local single-user mode has no account session: only the desktop app's
	// own window (desktop gate cookie) or a same-origin browser page counts;
	// a plain loopback script does not send those markers.
	if c.app != nil && c.app.Auth() == nil && c.r != nil && c.trustedLocal() && c.localBrowser() {
		return nil
	}
	return apiErr(403, "Roadmap changes must be accepted by a person in the ARK app (Map > Roadmap).", codeHumanConfirmRequired)
}
