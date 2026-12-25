// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

const (
	// RoadmapMaxLaneBranches caps optional named branch definitions per lane.
	RoadmapMaxLaneBranches = 24
)

var roadmapBranchStatuses = map[string]bool{
	"":        true,
	"active":  true,
	"merged":  true,
	"dropped": true,
}

func cleanRoadmapBranchStatus(v any, where string) (string, error) {
	if v == nil {
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", storeErr("%s must be active, merged or dropped", where)
	}
	s = pytext.Strip(s)
	if !roadmapBranchStatuses[s] {
		return "", storeErr("%s must be active, merged or dropped", where)
	}
	return s, nil
}

func cleanRoadmapOptionalID(v any, where string) (string, error) {
	if v == nil {
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", storeErr("%s must be 1 to 40 letters, digits, - or _", where)
	}
	s = pytext.Strip(s)
	if s == "" {
		return "", nil
	}
	if !roadmapIDRe.MatchString(s) {
		return "", storeErr("%s must be 1 to 40 letters, digits, - or _", where)
	}
	return s, nil
}

func cleanRoadmapLaneBranches(raw any, laneID string) ([]any, error) {
	if raw == nil {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, storeErr("lane %s: branches must be a list", laneID)
	}
	if len(list) > RoadmapMaxLaneBranches {
		return nil, storeErr("lane %s: branches: at most %d (got %d)", laneID, RoadmapMaxLaneBranches, len(list))
	}
	out := make([]any, 0, len(list))
	seen := map[string]bool{}
	for i, item := range list {
		o, ok := item.(*pyjson.Object)
		if !ok {
			return nil, storeErr("lane %s: branches[%d] must be an object", laneID, i)
		}
		bid, err := roadmapID(o, "lane "+laneID+" branch", seen)
		if err != nil {
			return nil, err
		}
		at := "lane " + laneID + " branch " + bid + ": "
		name, err := cleanTextField(o.Value("name"), at+"name", 24, true)
		if err != nil {
			return nil, err
		}
		purpose, err := cleanTextField(o.Value("purpose"), at+"purpose", 60, false)
		if err != nil {
			return nil, err
		}
		status, err := cleanRoadmapBranchStatus(o.Value("status"), at+"status")
		if err != nil {
			return nil, err
		}
		parent, err := cleanRoadmapOptionalID(o.Value("parent"), at+"parent")
		if err != nil {
			return nil, err
		}
		br := pyjson.NewObject("id", bid, "name", name)
		if purpose != "" {
			br.Set("purpose", purpose)
		}
		if status != "" {
			br.Set("status", status)
		}
		if parent != "" {
			br.Set("parent", parent)
		}
		out = append(out, br)
	}
	return out, nil
}

// cleanRoadmapLane validates one research line (lane) object, preserving full
// backward compatibility with legacy docs while accepting optional purpose and
// named branch metadata (T-0857, D-0724).
func cleanRoadmapLane(o *pyjson.Object, laneIDs map[string]bool) (*pyjson.Object, error) {
	id, err := roadmapID(o, "lane", laneIDs)
	if err != nil {
		return nil, err
	}
	lane := pyjson.NewObject("id", id)
	name, err := cleanTextField(o.Value("name"), "lane "+id+": name", 24, true)
	if err != nil {
		return nil, err
	}
	lane.Set("name", name)
	purpose, err := cleanTextField(o.Value("purpose"), "lane "+id+": purpose", 60, false)
	if err != nil {
		return nil, err
	}
	question, err := cleanTextField(o.Value("question"), "lane "+id+": question", 60, purpose == "")
	if err != nil {
		return nil, err
	}
	if question == "" {
		question = purpose
	}
	lane.Set("question", question)
	if purpose != "" {
		lane.Set("purpose", purpose)
	}
	for _, f := range []string{"now", "next"} {
		text, err := cleanTextField(o.Value(f), "lane "+id+": "+f, 60, false)
		if err != nil {
			return nil, err
		}
		lane.Set(f, text)
	}
	branches, err := cleanRoadmapLaneBranches(o.Value("branches"), id)
	if err != nil {
		return nil, err
	}
	if len(branches) > 0 {
		lane.Set("branches", branches)
	}
	return lane, nil
}

// cleanRoadmapPointBranch validates optional branch metadata on a point and
// writes only non-empty fields so legacy documents stay compact.
func cleanRoadmapPointBranch(o, pt *pyjson.Object, at string) error {
	branchID, err := cleanRoadmapOptionalID(o.Value("branch_id"), at+"branch_id")
	if err != nil {
		return err
	}
	branchName, err := cleanTextField(o.Value("branch_name"), at+"branch_name", 24, false)
	if err != nil {
		return err
	}
	branchPurpose, err := cleanTextField(o.Value("branch_purpose"), at+"branch_purpose", 60, false)
	if err != nil {
		return err
	}
	branchStatus, err := cleanRoadmapBranchStatus(o.Value("branch_status"), at+"branch_status")
	if err != nil {
		return err
	}
	if branchID != "" {
		pt.Set("branch_id", branchID)
	}
	if branchName != "" {
		pt.Set("branch_name", branchName)
	}
	if branchPurpose != "" {
		pt.Set("branch_purpose", branchPurpose)
	}
	if branchStatus != "" {
		pt.Set("branch_status", branchStatus)
	}
	return nil
}
