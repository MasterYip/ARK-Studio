// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package autoresearch

import (
	"context"
	"fmt"
	"strings"
)

// RedlineCriticRejected marks a candidate blocked by an independent
// clean-context Critic verdict (anti-cheat, semantic gaming, or leakage).
const RedlineCriticRejected = "critic_rejected"

// CriticVerdict carries the decision of an independent clean-context Critic
// inspecting a candidate diff/result outside the proposer's context.
type CriticVerdict struct {
	Approved bool     `json:"approved"`
	Reviewer string   `json:"reviewer,omitempty"`
	Reason   string   `json:"reason,omitempty"`
	Flags    []string `json:"flags,omitempty"`
}

// CriticRequest provides clean-context inputs to a CriticHook implementation.
type CriticRequest struct {
	Run   *Run
	Round int
	Cand  RoundCandidate
	Diff  string
}

// CriticHook reviews a candidate independently of the proposer context.
type CriticHook interface {
	Review(ctx context.Context, req CriticRequest) (CriticVerdict, error)
}

// CriticFunc adapts a plain function to CriticHook.
type CriticFunc func(ctx context.Context, req CriticRequest) (CriticVerdict, error)

// Review implements CriticHook.
func (f CriticFunc) Review(ctx context.Context, req CriticRequest) (CriticVerdict, error) {
	return f(ctx, req)
}

func criticHit(v CriticVerdict) *RedlineHit {
	reviewer := orStr(v.Reviewer, "critic")
	var parts []string
	if flags := cloneTrimmed(v.Flags); len(flags) > 0 {
		parts = append(parts, "flags="+strings.Join(flags, ","))
	}
	if reason := strings.TrimSpace(v.Reason); reason != "" {
		parts = append(parts, reason)
	}
	detail := "rejected by independent clean-context critic"
	if len(parts) > 0 {
		detail = fmt.Sprintf("critic (%s) rejected candidate: %s", reviewer, strings.Join(parts, "; "))
	}
	return &RedlineHit{
		Code:    RedlineCriticRejected,
		Target:  reviewer,
		Hard:    true,
		LabelZH: "独立审校（Critic）拦截：疑似作弊/语义投机/泄漏",
		Detail:  detail,
	}
}

// EvaluateCandidateCritic checks an explicit candidate Critic verdict field.
func EvaluateCandidateCritic(cand RoundCandidate) *RedlineHit {
	if cand.Critic == nil || cand.Critic.Approved {
		return nil
	}
	return criticHit(*cand.Critic)
}

// EvaluateCriticHook invokes hook when configured and fails closed on errors
// or rejections.
func EvaluateCriticHook(ctx context.Context, hook CriticHook, run *Run, nextRound int, cand RoundCandidate) *RedlineHit {
	if hook == nil {
		return nil
	}
	v, err := hook.Review(ctx, CriticRequest{
		Run:   run,
		Round: nextRound,
		Cand:  cand,
		Diff:  cand.Diff,
	})
	if err != nil {
		return &RedlineHit{
			Code:    RedlineCriticRejected,
			Target:  "critic_hook",
			Hard:    true,
			LabelZH: "独立审校（Critic）异常，按 fail-closed 拦截",
			Detail:  fmt.Sprintf("critic hook failed: %v", err),
		}
	}
	if !v.Approved {
		return criticHit(v)
	}
	return nil
}
