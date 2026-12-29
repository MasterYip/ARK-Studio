// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package autoresearch

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/skillkit"
)

// Hard RRSI search-control violation codes enforced alongside the 5 immutable
// safety redlines (T-1071 P0).
const (
	RedlineEditBudget      = "edit_budget_exceeded"
	RedlinePrunedComponent = "pruned_component"
)

// HistorySummary captures the skillkit.HistorySnapshot output projected onto a
// concrete Auto-Research run & target round index (zero duplicated RRSI math).
type HistorySummary struct {
	NextRound         int            `json:"next_round"`
	EditBudget        int            `json:"edit_budget"`
	PruneSet          []string       `json:"prune_set"`
	TriedComponents   []string       `json:"tried_components"`
	UntriedComponents []string       `json:"untried_components"`
	ReservedComponent string         `json:"reserved_component,omitempty"`
	StallFlag         bool           `json:"stall_flag"`
	AcceptedCounts    map[string]int `json:"accepted_counts"`
	FailureLessons    []string       `json:"failure_lessons,omitempty"`
	EditCount         int            `json:"edit_count,omitempty"`
}

// PolicyRejectError is returned by EvaluateAndAdvance when a candidate violates
// server-side RRSI edit budget (b_t) or prune_set constraints.
type PolicyRejectError struct {
	Code        string          `json:"code"`
	Message     string          `json:"error"`
	RedlineHits []RedlineHit    `json:"redline_hits"`
	Constraints *HistorySummary `json:"constraints,omitempty"`
}

func (e *PolicyRejectError) Error() string {
	return e.Message
}

func (e *PolicyRejectError) Unwrap() error {
	return ErrInvalidSpec
}

func isKnownComponent(c string) bool {
	for _, known := range skillkit.Components {
		if c == known {
			return true
		}
	}
	return false
}

func rrsiConfigObj(cfg RunConfig) *pyjson.Object {
	norm := cfg.Normalize()
	stallWindow := norm.Budget.StallWindow
	if stallWindow <= 0 {
		// skillkit enforces stall_window >= 1 for parity with rrsi.py;
		// BuildHistorySnapshot clears stall_flag / reserved_component when 0 disables stalls.
		stallWindow = 1
	}
	return pyjson.NewObject(
		"delta", norm.Budget.Delta,
		"beta0", norm.Budget.Beta0,
		"beta1", norm.Budget.Beta1,
		"b_min", int64(norm.Budget.BMin),
		"b_max", int64(norm.Budget.BMax),
		"T", int64(norm.Budget.MaxRounds),
		"stall_window", int64(stallWindow),
	)
}

func mapRoundVerdictForRRSI(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case VerdictKeep:
		return "accepted", true
	case VerdictDiscard, VerdictRollback:
		return "rejected", true
	case VerdictEscalate:
		return "invalid", true
	default:
		return "", false
	}
}

func toInt64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	default:
		return 0
	}
}

func toStringSlice(v any) []string {
	list, ok := v.([]any)
	if !ok || len(list) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s := strings.TrimSpace(pyjson.Str(item)); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// BuildHistorySnapshot delegates history tracking, prune_set derivation, stall
// detection, exploration reservation, and cosine-annealed edit budget b_t to
// skillkit.HistorySnapshot (converting lower_is_better deltas into
// higher-is-better coordinates so gains remain positive).
func BuildHistorySnapshot(run *Run, rounds []Round, nextRound int) (*HistorySummary, error) {
	if run == nil {
		return nil, ErrNotFound
	}
	norm := run.Config.Normalize()
	if nextRound <= 0 {
		nextRound = run.CurrentRound + 1
	}
	sign := 1.0
	if norm.Direction == "lower_is_better" {
		sign = -1.0
	}

	records := make([]any, 0, len(rounds))
	for _, rd := range rounds {
		verdict, include := mapRoundVerdictForRRSI(rd.Verdict)
		if !include {
			continue
		}
		rIdx := rd.RoundIndex - 1
		if rIdx < 0 {
			rIdx = 0
		}
		comp := strings.ToLower(strings.TrimSpace(rd.Component))
		if !isKnownComponent(comp) {
			comp = "config"
		}
		hyp := strings.TrimSpace(rd.Hypothesis)
		if hyp == "" {
			hyp = orStr(rd.Variant, fmt.Sprintf("round-%d", rd.RoundIndex))
		}
		dScore := 0.0
		if rd.DeltaScore != nil && !math.IsNaN(*rd.DeltaScore) && !math.IsInf(*rd.DeltaScore, 0) {
			dScore = sign * (*rd.DeltaScore)
		}
		dCost := 0.0
		if rd.DeltaCost != nil && !math.IsNaN(*rd.DeltaCost) && !math.IsInf(*rd.DeltaCost, 0) {
			if rd.PrevCost > 0 {
				dCost = *rd.DeltaCost / rd.PrevCost
			} else {
				dCost = *rd.DeltaCost
			}
		}
		records = append(records, pyjson.NewObject(
			"round", int64(rIdx),
			"component", comp,
			"hypothesis", hyp,
			"verdict", verdict,
			"delta_score", dScore,
			"delta_cost", dCost,
			"variant", rd.Variant,
			"commit", rd.CommitSHA,
			"evidence", rd.StopReason,
		))
	}

	snap, err := skillkit.HistorySnapshot(pyjson.NewObject(
		"records", records,
		"config", rrsiConfigObj(norm),
	))
	if err != nil {
		return nil, err
	}

	// Derive annealed edit budget b_t for nextRound (1-indexed -> 0-indexed table slot).
	bT := norm.Budget.BMax
	if table, ok := snap.Value("budget").([]any); ok && len(table) > 0 {
		idx := nextRound - 1
		switch {
		case idx < 0:
			bT = int(toInt64(table[0]))
		case idx >= len(table):
			bT = norm.Budget.BMin
		default:
			bT = int(toInt64(table[idx]))
		}
	}
	if bT < 1 {
		bT = 1
	}

	accepted := map[string]int{}
	if accObj, ok := snap.Value("accepted_counts").(*pyjson.Object); ok && accObj != nil {
		for _, k := range accObj.Keys() {
			accepted[k] = int(toInt64(accObj.Value(k)))
		}
	}

	stallFlag := pyjson.Truthy(snap.Value("stall_flag"))
	reserved := ""
	if expObj, ok := snap.Value("exploration").(*pyjson.Object); ok && expObj != nil {
		reserved = strings.TrimSpace(pyjson.Str(expObj.Value("reserved_component")))
	}
	if norm.Budget.StallWindow == 0 {
		stallFlag = false
		reserved = ""
	}

	return &HistorySummary{
		NextRound:         nextRound,
		EditBudget:        bT,
		PruneSet:          toStringSlice(snap.Value("prune_set")),
		TriedComponents:   toStringSlice(snap.Value("tried_components")),
		UntriedComponents: toStringSlice(snap.Value("untried_components")),
		ReservedComponent: reserved,
		StallFlag:         stallFlag,
		AcceptedCounts:    accepted,
		FailureLessons:    buildFailureLessons(rounds, 5),
	}, nil
}

func buildFailureLessons(rounds []Round, maxLessons int) []string {
	if len(rounds) == 0 || maxLessons <= 0 {
		return nil
	}
	var lessons []string
	for i := len(rounds) - 1; i >= 0 && len(lessons) < maxLessons; i-- {
		rd := rounds[i]
		if rd.Verdict == VerdictKeep || rd.Verdict == VerdictPending {
			continue
		}
		comp := orStr(strings.ToLower(strings.TrimSpace(rd.Component)), "config")
		variant := orStr(rd.Variant, fmt.Sprintf("r%d", rd.RoundIndex))
		hyp := strings.TrimSpace(rd.Hypothesis)
		if hyp == "" {
			hyp = "no hypothesis recorded"
		}
		reason := strings.TrimSpace(rd.StopReason)
		if reason == "" {
			reason = strings.TrimSpace(rd.DiffSummary)
		}
		if len(reason) > 160 {
			reason = reason[:157] + "..."
		}
		if len(hyp) > 120 {
			hyp = hyp[:117] + "..."
		}
		line := fmt.Sprintf("R%d (`%s`, component=`%s`, verdict=`%s`): %s", rd.RoundIndex, variant, comp, rd.Verdict, hyp)
		if reason != "" {
			line += " — " + reason
		}
		lessons = append(lessons, line)
	}
	// Present chronologically (oldest -> newest).
	for i, j := 0, len(lessons)-1; i < j; i, j = i+1, j-1 {
		lessons[i], lessons[j] = lessons[j], lessons[i]
	}
	return lessons
}

// CountCandidateEdits counts atomic edits submitted in a candidate:
// explicit Edits length takes precedence, else unique ChangedFiles, else
// unified diff file headers (or 1 for a headerless non-empty diff).
func CountCandidateEdits(cand RoundCandidate) int {
	if len(cand.Edits) > 0 {
		return len(cand.Edits)
	}
	if files := cloneTrimmed(cand.ChangedFiles); len(files) > 0 {
		seen := make(map[string]struct{}, len(files))
		for _, f := range files {
			seen[cleanRelPath(f)] = struct{}{}
		}
		return len(seen)
	}
	diff := strings.TrimSpace(cand.Diff)
	if diff == "" {
		return 0
	}
	headers := map[string]struct{}{}
	for _, line := range strings.Split(strings.ReplaceAll(diff, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "+++ ") {
			target := strings.TrimSpace(strings.TrimPrefix(line, "+++ "))
			if target != "" && target != "/dev/null" {
				headers[strings.TrimPrefix(target, "b/")] = struct{}{}
			}
		}
	}
	if len(headers) > 0 {
		return len(headers)
	}
	return 1
}

// ResolveCandidateComponents returns the sorted set of components touched by
// cand, combining explicit declarations with evidence-backed recovery via
// skillkit.ValidateEdit so mislabeled structural diffs cannot evade prune_set.
func ResolveCandidateComponents(cand RoundCandidate) []string {
	set := map[string]struct{}{}
	add := func(c string) {
		c = strings.ToLower(strings.TrimSpace(c))
		if c != "" {
			set[c] = struct{}{}
		}
	}
	for _, e := range cand.Edits {
		add(e.Component)
	}
	add(cand.Component)

	if strings.TrimSpace(cand.Diff) != "" {
		declared := strings.ToLower(strings.TrimSpace(cand.Component))
		res := skillkit.ValidateEdit(pyjson.NewObject(
			"component", declared,
			"diff", cand.Diff,
		))
		if res != nil {
			inferred := strings.ToLower(strings.TrimSpace(pyjson.Str(res.Value("component"))))
			evidence := pyjson.Truthy(res.Value("evidence"))
			if evidence {
				add(inferred)
			} else if len(set) == 0 && skillkit.TextOnly(cand.Diff) {
				add("prompt")
			}
		}
	}
	if len(set) == 0 && (len(cand.ChangedFiles) > 0 || strings.TrimSpace(cand.Diff) != "") {
		add("config")
	}
	out := make([]string, 0, len(set))
	for c := range set {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// CheckHistoryConstraints enforces annealed edit budget b_t and prune_set
// membership using the skillkit.HistorySnapshot derived from prior rounds.
func CheckHistoryConstraints(run *Run, rounds []Round, cand RoundCandidate) (*HistorySummary, []RedlineHit, error) {
	summary, err := BuildHistorySnapshot(run, rounds, run.CurrentRound+1)
	if err != nil {
		return nil, nil, err
	}
	editCount := CountCandidateEdits(cand)
	summary.EditCount = editCount

	var hits []RedlineHit
	if editCount > summary.EditBudget {
		hits = append(hits, RedlineHit{
			Code:    RedlineEditBudget,
			Target:  fmt.Sprintf("b_%d=%d", summary.NextRound-1, summary.EditBudget),
			Hard:    true,
			LabelZH: "超出当前轮次退火编辑预算 b_t",
			Detail:  fmt.Sprintf("candidate has %d edit(s), exceeding annealed edit budget b_t=%d for round %d", editCount, summary.EditBudget, summary.NextRound),
		})
	}
	if len(summary.PruneSet) > 0 {
		pruned := make(map[string]struct{}, len(summary.PruneSet))
		for _, c := range summary.PruneSet {
			pruned[strings.ToLower(strings.TrimSpace(c))] = struct{}{}
		}
		for _, comp := range ResolveCandidateComponents(cand) {
			if _, blocked := pruned[comp]; blocked {
				hits = append(hits, RedlineHit{
					Code:    RedlinePrunedComponent,
					Target:  comp,
					Hard:    true,
					LabelZH: "触碰已剪枝组件（prune_set）",
					Detail:  fmt.Sprintf("component %q is in prune_set [%s] due to zero recent yield", comp, strings.Join(summary.PruneSet, ", ")),
				})
			}
		}
	}
	return summary, hits, nil
}
