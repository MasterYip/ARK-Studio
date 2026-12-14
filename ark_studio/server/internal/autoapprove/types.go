// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Package autoapprove implements T-0598 / D-0423 Option A: per-project
// Assistant auto-approval configuration, deterministic hard safety redlines,
// bidirectional user preference memory, structured LLM + heuristic evaluation,
// cooldown records, and one-click undo state tracking.
package autoapprove

import "strings"

const (
	// ActorName is the auditable actor written to activity logs and comments
	// when the Assistant executes an auto-approval.
	ActorName = "assistant:auto-approver"

	ModeOff    = "off"
	ModeShadow = "shadow"
	ModeAuto   = "auto"

	StatusShadow          = "shadow"
	StatusPendingCooldown = "pending_cooldown"
	StatusExecuted        = "executed"
	StatusCancelled       = "cancelled"
	StatusUndone          = "undone"

	DecisionAutoAct       = "auto_act"
	DecisionEscalateHuman = "escalate_human"

	PolarityPositive = "positive"
	PolarityNegative = "negative"

	DefaultThreshold          = 75
	DefaultCooldownSec        = 60
	DefaultMaxConsecutiveAuto = 10
	MaxRecords                = 200
	MaxPreferences            = 200
)

// AllowedKinds configures which review/decision classes are eligible for
// auto-approval when mode is "shadow" or "auto".
type AllowedKinds struct {
	PlanApproval        bool `json:"plan_approval"`
	DecisionRecommended bool `json:"decision_recommended"`
	DeliveryAcceptance  bool `json:"delivery_acceptance"`
}

// Config is the per-project auto-approval policy. Default mode is "off" so
// opt-in is strictly safe.
type Config struct {
	Mode               string       `json:"mode"`
	Threshold          int          `json:"threshold"`
	AllowedKinds       AllowedKinds `json:"allowed_kinds"`
	CooldownSec        int          `json:"cooldown_sec"`
	MaxConsecutiveAuto int          `json:"max_consecutive_auto"`
	ConsecutiveAuto    int          `json:"consecutive_auto"`
}

// DefaultConfig returns the safe opt-in default policy (D-0423 Option A).
func DefaultConfig() Config {
	return Config{
		Mode:      ModeOff,
		Threshold: DefaultThreshold,
		AllowedKinds: AllowedKinds{
			PlanApproval:        true,
			DecisionRecommended: true,
			DeliveryAcceptance:  false,
		},
		CooldownSec:        DefaultCooldownSec,
		MaxConsecutiveAuto: DefaultMaxConsecutiveAuto,
		ConsecutiveAuto:    0,
	}
}

// NormalizeConfig clamps and validates a Config in-place-safe fashion.
func NormalizeConfig(cfg Config) Config {
	switch strings.ToLower(strings.TrimSpace(cfg.Mode)) {
	case ModeShadow:
		cfg.Mode = ModeShadow
	case ModeAuto:
		cfg.Mode = ModeAuto
	default:
		cfg.Mode = ModeOff
	}
	if cfg.Threshold < 0 {
		cfg.Threshold = 0
	} else if cfg.Threshold > 100 {
		cfg.Threshold = 100
	}
	if cfg.CooldownSec < 0 {
		cfg.CooldownSec = 0
	} else if cfg.CooldownSec > 3600 {
		cfg.CooldownSec = 3600
	}
	if cfg.MaxConsecutiveAuto <= 0 {
		cfg.MaxConsecutiveAuto = DefaultMaxConsecutiveAuto
	} else if cfg.MaxConsecutiveAuto > 100 {
		cfg.MaxConsecutiveAuto = 100
	}
	if cfg.ConsecutiveAuto < 0 {
		cfg.ConsecutiveAuto = 0
	}
	return cfg
}

// PreferenceMatch scopes a learned user preference to unit types, review
// kinds, branches, and tags.
type PreferenceMatch struct {
	UnitType   string   `json:"unit_type,omitempty"`
	ReviewKind string   `json:"review_kind,omitempty"`
	Branches   []string `json:"branches,omitempty"`
	Tags       []string `json:"tags,omitempty"`
}

// Preference is one bidirectional user preference rule stored per project.
// Positive rules are learned from "减少类似推送（自动审批）"; negative rules are
// automatically recorded when a human clicks "撤回并改判 / 退回".
type Preference struct {
	ID        string          `json:"id"`
	Polarity  string          `json:"polarity"` // "positive" | "negative"
	RuleText  string          `json:"rule_text"`
	SourceUID string          `json:"source_uid,omitempty"`
	Match     PreferenceMatch `json:"match"`
	Hits      int             `json:"hits"`
	Enabled   bool            `json:"enabled"`
	CreatedAt string          `json:"created_at"`
	UpdatedAt string          `json:"updated_at"`
}

// Candidate is the normalized review/decision item evaluated by CheckRedlines
// and Evaluate.
type Candidate struct {
	TargetKind         string   `json:"target_kind"` // "unit" | "decision" | "review_group"
	TargetRef          string   `json:"target_ref"`  // UID or RG-n
	UnitType           string   `json:"unit_type,omitempty"`
	Status             string   `json:"status,omitempty"`
	Importance         string   `json:"importance,omitempty"`
	Title              string   `json:"title"`
	Body               string   `json:"body,omitempty"`
	ReviewKind         string   `json:"review_kind,omitempty"` // "approval" | "acceptance" | "decision" | ""
	ReviewNote         string   `json:"review_note,omitempty"`
	Tags               []string `json:"tags,omitempty"`
	Branches           []string `json:"branches,omitempty"`
	MemberUIDs         []string `json:"member_uids,omitempty"`
	Actor              string   `json:"actor,omitempty"`
	HasFailedClaims    bool     `json:"has_failed_claims,omitempty"`
	HasUnresolvedHuman bool     `json:"has_unresolved_human,omitempty"`
	ConsecutiveAuto    int      `json:"consecutive_auto,omitempty"`
	MaxConsecutiveAuto int      `json:"max_consecutive_auto,omitempty"`
}

// EvalResult is the output of evaluating a Candidate.
type EvalResult struct {
	Decision       string   `json:"decision"` // "auto_act" | "escalate_human"
	Action         string   `json:"action"`   // "accept" | "decide" | "none"
	ChosenOption   string   `json:"chosen_option,omitempty"`
	Confidence     int      `json:"confidence"`
	Risk           string   `json:"risk"` // "low" | "medium" | "high"
	Rationale      string   `json:"rationale"`
	RedlineHits    []string `json:"redline_hits,omitempty"`
	MatchedPrefIDs []string `json:"matched_pref_ids,omitempty"`
	UsedLLM        bool     `json:"used_llm"`
}

// Record persists one evaluation / shadow suggestion / pending cooldown /
// executed / cancelled / undone auto-approval entry for audit and UI display.
type Record struct {
	ID             string   `json:"id"`
	TargetKind     string   `json:"target_kind"`
	TargetRef      string   `json:"target_ref"`
	Title          string   `json:"title"`
	UnitType       string   `json:"unit_type,omitempty"`
	ReviewKind     string   `json:"review_kind,omitempty"`
	Branches       []string `json:"branches,omitempty"`
	Tags           []string `json:"tags,omitempty"`
	MemberUIDs     []string `json:"member_uids,omitempty"`
	PreviousStatus string   `json:"previous_status,omitempty"`
	Decision       string   `json:"decision"`
	Action         string   `json:"action"`
	ChosenOption   string   `json:"chosen_option,omitempty"`
	Confidence     int      `json:"confidence"`
	Risk           string   `json:"risk"`
	Rationale      string   `json:"rationale"`
	RedlineHits    []string `json:"redline_hits,omitempty"`
	MatchedPrefIDs []string `json:"matched_pref_ids,omitempty"`
	Status         string   `json:"status"`
	Mode           string   `json:"mode"`
	ExecuteAt      string   `json:"execute_at,omitempty"`
	ExecutedAt     string   `json:"executed_at,omitempty"`
	CancelledAt    string   `json:"cancelled_at,omitempty"`
	UndoneAt       string   `json:"undone_at,omitempty"`
	UndoReason     string   `json:"undo_reason,omitempty"`
	Actor          string   `json:"actor"`
	CreatedAt      string   `json:"created_at"`
	UpdatedAt      string   `json:"updated_at"`
}

// EffectiveReviewKind normalizes a candidate into one of "decision",
// "approval" (plan approval), or "acceptance" (delivery acceptance).
func EffectiveReviewKind(c Candidate) string {
	if strings.EqualFold(c.TargetKind, "decision") || strings.EqualFold(c.UnitType, "decision") {
		return "decision"
	}
	switch strings.ToLower(strings.TrimSpace(c.ReviewKind)) {
	case "approval", "approve", "plan", "plan_approval":
		return "approval"
	default:
		return "acceptance"
	}
}

// KindAllowed reports whether cfg.AllowedKinds permits evaluating/acting on c.
func KindAllowed(cfg Config, c Candidate) bool {
	switch EffectiveReviewKind(c) {
	case "decision":
		return cfg.AllowedKinds.DecisionRecommended
	case "approval":
		return cfg.AllowedKinds.PlanApproval
	default:
		return cfg.AllowedKinds.DeliveryAcceptance
	}
}
