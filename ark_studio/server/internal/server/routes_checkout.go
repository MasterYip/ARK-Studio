// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only (T-0759 / P0-1): HTTP endpoints for transactional atomic task checkout locks.
//
//   POST /api/agent/v1/units/{uid}/checkout        acquire or renew exclusive lease (409 UNIT_CHECKED_OUT on conflict)
//   POST /api/agent/v1/units/{uid}/release         release caller's own lease (409 if held by another live session)
//   POST /api/agent/v1/units/{uid}/force-release   admin-only force release via agent API
//   POST /api/units/{uid}/checkout/force-release   admin/project-manager force release from Web UI

import (
	"context"
	"errors"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/store"
)

var (
	reAgentUnitCheckout     = pyRe(`^/api/agent/v1/units/([^/]+)/checkout$`, false)
	reAgentUnitRelease      = pyRe(`^/api/agent/v1/units/([^/]+)/release$`, false)
	reAgentUnitForceRelease = pyRe(`^/api/agent/v1/units/([^/]+)/force-release$`, false)
	reUnitForceRelease      = pyRe(`^/api/units/([^/]+)/checkout/force-release$`, false)

	checkoutGoOnly = []PortedRoute{
		{`goonly:regex:^/api/agent/v1/units/([^/]+)/checkout$`, "POST"},
		{`goonly:regex:^/api/agent/v1/units/([^/]+)/release$`, "POST"},
		{`goonly:regex:^/api/agent/v1/units/([^/]+)/force-release$`, "POST"},
		{`goonly:regex:^/api/units/([^/]+)/checkout/force-release$`, "POST"},
	}
)

func init() { GoOnlyRoutes = append(GoOnlyRoutes, checkoutGoOnly...) }

func (c *reqCtx) checkoutAliveFn() store.LeaseAliveFunc {
	return func(sessionID string, managed bool) bool {
		if !managed || sessionID == "" || c.app.Sessions == nil {
			return true
		}
		return c.app.sessionCheckoutAlive(sessionID)
	}
}

func (c *reqCtx) checkoutHolder(body *pyjson.Object, actor string) (sessionID string, managed bool) {
	if sid, _ := c.agentSessionLink(); sid != "" {
		return sid, true
	}
	self := c.agentSelf()
	if self.AgentSession != "" {
		return self.AgentSession, false
	}
	if body != nil {
		if raw := strings.TrimSpace(strOrEmptyAny(body.Value("session_id"))); raw != "" && reAgentSessionID.MatchString(raw) {
			return raw, false
		}
		if runID := strings.TrimSpace(strOrEmptyAny(body.Value("run_id"))); runID != "" && reAgentSessionID.MatchString(runID) {
			return "run:" + runID, false
		}
	}
	if self.Token != "" {
		return "token:" + self.Token, false
	}
	return "actor:" + agentActor(actor), false
}

func (c *reqCtx) checkoutCallerID(body *pyjson.Object, actor string) string {
	id, _ := c.checkoutHolder(body, actor)
	return id
}

func (c *reqCtx) sendCheckoutConflict(ce *store.CheckoutConflictError) error {
	holder := ce.Holder.Object()
	c.annotateCheckoutObject(holder)
	c.drainUnreadBody()
	c.sendJSON(409, pyjson.NewObject(
		"ok", false,
		"error", pyjson.NewObject(
			"status", int64(409),
			"code", "UNIT_CHECKED_OUT",
			"message", ce.Error(),
		),
		"checkout", holder,
	), headerList{{"Connection", "close"}})
	return nil
}

func (c *reqCtx) annotateCheckoutObject(co *pyjson.Object) {
	if co == nil {
		return
	}
	sid := pyjson.Str(co.Value("session_id"))
	managed := pyjson.Truthy(co.Value("managed_session"))
	alive := true
	if managed && sid != "" && c.app.Sessions != nil {
		alive = c.app.sessionCheckoutAlive(sid)
	}
	co.Set("session_alive", alive)
	if selfID := c.agentSelf().Session; selfID != "" {
		co.Set("owned_by_you", sid == selfID)
	} else if agentSess := c.agentSelf().AgentSession; agentSess != "" {
		co.Set("owned_by_you", sid == agentSess)
	}
}

func (c *reqCtx) annotateUnitCheckout(unit *pyjson.Object) {
	if unit == nil {
		return
	}
	if co, ok := unit.Value("checkout").(*pyjson.Object); ok && co != nil {
		c.annotateCheckoutObject(co)
	}
}

func (c *reqCtx) annotateUnitsCheckouts(payload *pyjson.Object) {
	if payload == nil {
		return
	}
	switch items := payload.Value("items").(type) {
	case []*pyjson.Object:
		for _, u := range items {
			c.annotateUnitCheckout(u)
		}
	case []any:
		for _, raw := range items {
			if u, ok := raw.(*pyjson.Object); ok {
				c.annotateUnitCheckout(u)
			}
		}
	}
}

// agentCheckoutPost handles /api/agent/v1/units/{uid}/{checkout,release,force-release}.
func (c *reqCtx) agentCheckoutPost(p *project.Project, path string, body *pyjson.Object, actor string) (bool, error) {
	if m := reAgentUnitCheckout.FindStringSubmatch(path); m != nil {
		var ttl time.Duration
		if body != nil {
			if raw := body.Value("ttl_seconds"); raw != nil {
				n, err := store.PyInt(raw)
				if err != nil {
					return true, apiErr(400, "ttl_seconds must be an integer.", "BAD_TTL")
				}
				ttl = time.Duration(n) * time.Second
			}
		}
		sid, managed := c.checkoutHolder(body, actor)
		runID, note := "", ""
		if body != nil {
			runID = strings.TrimSpace(strOrEmptyAny(body.Value("run_id")))
			note = strings.TrimSpace(strOrEmptyAny(body.Value("note")))
		}
		res, err := p.Store.CheckoutUnit(c.ctx, m[1], store.CheckoutReq{
			SessionID:      sid,
			ManagedSession: managed,
			Actor:          agentActor(actor),
			RunID:          runID,
			Note:           note,
			TTL:            ttl,
		}, c.checkoutAliveFn())
		if err != nil {
			var ce *store.CheckoutConflictError
			if errors.As(err, &ce) {
				return true, c.sendCheckoutConflict(ce)
			}
			return true, err
		}
		invalidateBoardCache()
		leaseObj := res.Lease.Object()
		c.annotateCheckoutObject(leaseObj)
		out := pyjson.NewObject(
			"uid", res.Lease.UnitUID,
			"checkout", leaseObj,
			"renewed", res.Renewed,
			"reclaimed", res.Reclaimed,
		)
		if res.ReclaimedFrom != nil {
			out.Set("reclaim_reason", res.ReclaimReason)
			out.Set("reclaimed_from", res.ReclaimedFrom.Object())
		}
		c.ok(out)
		return true, nil
	}

	if m := reAgentUnitRelease.FindStringSubmatch(path); m != nil {
		sid := c.checkoutCallerID(body, actor)
		res, err := p.Store.ReleaseUnit(c.ctx, m[1], sid, agentActor(actor), false, c.checkoutAliveFn())
		if err != nil {
			var ce *store.CheckoutConflictError
			if errors.As(err, &ce) {
				return true, c.sendCheckoutConflict(ce)
			}
			return true, err
		}
		if res.Released {
			invalidateBoardCache()
		}
		out := pyjson.NewObject("uid", res.UnitUID, "released", res.Released, "forced", false)
		if res.Previous != nil {
			out.Set("previous", res.Previous.Object())
		}
		c.ok(out)
		return true, nil
	}

	if m := reAgentUnitForceRelease.FindStringSubmatch(path); m != nil {
		if _, err := c.require("admin"); err != nil {
			return true, err
		}
		res, err := p.Store.ReleaseUnit(c.ctx, m[1], "", actor, true, c.checkoutAliveFn())
		if err != nil {
			return true, err
		}
		if res.Released {
			invalidateBoardCache()
		}
		out := pyjson.NewObject("uid", res.UnitUID, "released", res.Released, "forced", true)
		if res.Previous != nil {
			out.Set("previous", res.Previous.Object())
		}
		c.ok(out)
		return true, nil
	}
	return false, nil
}

// unitCheckoutPost handles POST /api/units/{uid}/checkout/force-release (Web UI admin force release).
func (c *reqCtx) unitCheckoutPost(path string, _ *pyjson.Object, actor string) (bool, error) {
	m := reUnitForceRelease.FindStringSubmatch(path)
	if m == nil {
		return false, nil
	}
	p, err := c.requireManage()
	if err != nil {
		return true, err
	}
	res, err := p.Store.ReleaseUnit(c.ctx, m[1], "", actor, true, c.checkoutAliveFn())
	if err != nil {
		return true, err
	}
	if res.Released {
		invalidateBoardCache()
	}
	out := pyjson.NewObject("uid", res.UnitUID, "released", res.Released, "forced", true)
	if res.Previous != nil {
		out.Set("previous", res.Previous.Object())
	}
	c.ok(out)
	return true, nil
}

// enforceCheckoutWriteGuard prevents another agent session from directly
// overwriting a unit (POST /api/agent/v1/units/{uid}) while a DIFFERENT live,
// unexpired session holds an exclusive checkout lease on it.  Stale (expired or
// dead-session) leases are auto-reaped so forgotten locks never stall writes.
func (c *reqCtx) enforceCheckoutWriteGuard(p *project.Project, ref string, body *pyjson.Object, actor string) (bool, error) {
	if p == nil || ref == "" {
		return false, nil
	}
	lease, err := p.Store.GetCheckout(c.ctx, ref)
	if err != nil || lease == nil {
		return false, nil
	}
	alive := c.checkoutAliveFn()
	if reason := store.LeaseReclaimReason(*lease, clock.Now().UTC(), alive); reason != "" {
		if rel, rerr := p.Store.ReleaseUnit(c.ctx, ref, "", agentActor(actor), true, alive); rerr == nil && rel != nil && rel.Released {
			invalidateBoardCache()
		}
		return false, nil
	}
	callerID := c.checkoutCallerID(body, actor)
	if callerID == lease.SessionID {
		return false, nil
	}
	if body != nil && pyjson.Truthy(body.Value("force")) {
		if _, err := c.require("admin"); err == nil {
			return false, nil
		}
	}
	return true, c.sendCheckoutConflict(&store.CheckoutConflictError{UnitUID: lease.UnitUID, Holder: *lease})
}

// autoReleasePresenceDone releases the caller's checkout lease(s) when an agent
// reports presence state="done" (Core Rule C9), preventing forgotten locks.
func (c *reqCtx) autoReleasePresenceDone(p *project.Project, uid string, body *pyjson.Object, actor string) {
	if p == nil {
		return
	}
	sid := c.checkoutCallerID(body, actor)
	if sid == "" {
		return
	}
	if uid != "" {
		if rel, err := p.Store.ReleaseUnitIfHeldBy(c.ctx, uid, sid, agentActor(actor), "presence_done"); err == nil && rel {
			invalidateBoardCache()
		}
		return
	}
	if uids, err := p.Store.ReleaseSessionLeases(c.ctx, sid, agentActor(actor), "presence_done"); err == nil && len(uids) > 0 {
		invalidateBoardCache()
	}
}

// autoReleaseReviewGroup releases checkout leases on review-group members:
// when an agent submits/updates a review group (P6 keeps member status=active),
// only the submitting session's own leases are released; when a human decides a
// review group (accept/send-back), leases on decided members are cleared.
func (c *reqCtx) autoReleaseReviewGroup(p *project.Project, g *pyjson.Object, actor string, submittedByAgent bool) {
	if p == nil || g == nil {
		return
	}
	members, ok := g.Value("members").([]any)
	if !ok || len(members) == 0 {
		return
	}
	changed := false
	if submittedByAgent {
		sid := c.checkoutCallerID(nil, actor)
		if sid == "" {
			return
		}
		for _, raw := range members {
			m, ok := raw.(*pyjson.Object)
			if !ok {
				continue
			}
			if uid := pyjson.Str(m.Value("uid")); uid != "" {
				if rel, err := p.Store.ReleaseUnitIfHeldBy(c.ctx, uid, sid, agentActor(actor), "review_group_submitted"); err == nil && rel {
					changed = true
				}
			}
		}
	} else {
		for _, raw := range members {
			m, ok := raw.(*pyjson.Object)
			if !ok {
				continue
			}
			if uid := pyjson.Str(m.Value("uid")); uid != "" {
				if rel, err := p.Store.ReleaseUnit(c.ctx, uid, "", actor, true, c.checkoutAliveFn()); err == nil && rel != nil && rel.Released {
					changed = true
				}
			}
		}
	}
	if changed {
		invalidateBoardCache()
	}
}

// autoReleasePeerHandoff releases the sender's checkout lease on unitUID when
// handing off the task to a peer session so the receiver can checkout immediately.
func (c *reqCtx) autoReleasePeerHandoff(p *project.Project, unitUID, senderSession string, body *pyjson.Object, actor string) bool {
	if p == nil || unitUID == "" {
		return false
	}
	sid := strings.TrimSpace(senderSession)
	if sid == "" {
		sid = c.checkoutCallerID(body, actor)
	}
	if sid == "" {
		return false
	}
	rel, err := p.Store.ReleaseUnitIfHeldBy(c.ctx, unitUID, sid, agentActor(actor), "peer_handoff")
	if err == nil && rel {
		invalidateBoardCache()
		return true
	}
	return false
}

// onSessionCheckoutCleanup automatically releases all checkout leases held by a
// managed ARK session when it closes, is deleted, exits, or finishes a turn
// cleanly/with error (preserving leases only while outcome=="waiting" for human input).
func (a *App) onSessionCheckoutCleanup(p *project.Project, s *sessions.Session, event sessions.SessionEvent) {
	if a == nil || p == nil || s == nil || s.ID == "" {
		return
	}
	reason := ""
	switch event {
	case sessions.EventSessionClosed:
		reason = "session_closed"
	case sessions.EventSessionDeleted:
		reason = "session_deleted"
	case sessions.EventProcessExited:
		reason = "process_exited"
	case sessions.EventTurnEnded:
		if a.Sessions != nil {
			if te, ok := a.Sessions.MetaValue(s, "turn_end").(*pyjson.Object); ok && te != nil {
				outcome := strings.TrimSpace(pyjson.Str(te.Value("outcome")))
				if outcome == "done" || outcome == "error" {
					reason = "turn_" + outcome
				}
			}
		}
	}
	if reason == "" {
		return
	}
	if uids, err := p.Store.ReleaseSessionLeases(context.Background(), s.ID, "system:session", reason); err == nil && len(uids) > 0 {
		invalidateBoardCache()
	}
}

func (c *reqCtx) checkoutCacheTag(p *project.Project) string {
	if p == nil {
		return ""
	}
	return p.Store.CheckoutCacheTag(c.ctx, c.checkoutAliveFn())
}
