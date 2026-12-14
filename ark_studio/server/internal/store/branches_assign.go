// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sqlitedb"
)

// AssignLineReq describes a batch research-line tag assignment operation
// (POST /api/project/branches/assign, T-0597).
type AssignLineReq struct {
	Branch  string
	Units   []string
	Subtree bool
	Mode    string // "add" (default) | "replace" | "remove"
	DryRun  bool
}

// AssignLine adds, replaces, or removes a line tag (<prefix>:<branch>) on the
// listed units (and optionally all non-archived part_of descendants) in a
// single audited batch. When DryRun is true, nothing is written and the exact
// planned changes are returned for preview.
func (s *Store) AssignLine(ctx context.Context, req AssignLineReq, actor string, who Who) (*pyjson.Object, error) {
	prefix := s.BranchPrefix()
	tag := s.BranchTag(req.Branch)
	if tag == "" {
		return nil, storeErr("branch must be a valid line name such as hoi/pilot")
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "add"
	}
	if mode != "add" && mode != "replace" && mode != "remove" {
		return nil, storeErr("mode must be add, replace, or remove")
	}
	var refs []string
	seenRef := map[string]bool{}
	for _, raw := range req.Units {
		ref := strings.TrimSpace(raw)
		if ref == "" || seenRef[ref] {
			continue
		}
		seenRef[ref] = true
		refs = append(refs, ref)
	}
	if len(refs) == 0 {
		return nil, storeErr("units is required")
	}

	type targetUnit struct {
		id         int64
		uid, title string
	}
	type unitChange struct {
		uid, title string
		add        []string
		remove     []string
	}

	var targets []targetUnit
	var changes []unitChange
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		seenID := map[int64]bool{}
		for _, ref := range refs {
			row, err := unitRowAny(ctx, q, ref)
			if err != nil {
				return err
			}
			if pyjson.Truthy(row.Get("archived")) {
				return storeErr("unit is archived: %s", ref)
			}
			id := row.Int("id")
			if seenID[id] {
				continue
			}
			seenID[id] = true
			targets = append(targets, targetUnit{id: id, uid: row.Str("uid"), title: row.Str("title")})
		}

		if req.Subtree && len(targets) > 0 {
			rows, err := sqlitedb.Query(ctx, q, "SELECT id, uid, title FROM units WHERE archived=0 ORDER BY id")
			if err != nil {
				return err
			}
			live := map[int64]targetUnit{}
			for _, r := range rows {
				live[r.Int("id")] = targetUnit{id: r.Int("id"), uid: r.Str("uid"), title: r.Str("title")}
			}
			links, err := sqlitedb.Query(ctx, q, "SELECT source_id, target_id FROM unit_links WHERE relation='part_of' ORDER BY id")
			if err != nil {
				return err
			}
			children := map[int64][]int64{}
			for _, l := range links {
				src, dst := l.Int("source_id"), l.Int("target_id")
				if src == dst {
					continue
				}
				if _, ok := live[src]; !ok {
					continue
				}
				children[dst] = append(children[dst], src)
			}
			queue := make([]int64, 0, len(targets))
			for _, t := range targets {
				queue = append(queue, t.id)
			}
			for len(queue) > 0 {
				cur := queue[0]
				queue = queue[1:]
				for _, childID := range children[cur] {
					if seenID[childID] {
						continue
					}
					seenID[childID] = true
					targets = append(targets, live[childID])
					queue = append(queue, childID)
				}
			}
		}

		ids := make([]int64, len(targets))
		for i, t := range targets {
			ids[i] = t.id
		}
		existing, err := branchTags(ctx, q, prefix, ids)
		if err != nil {
			return err
		}

		for _, t := range targets {
			cur := existing[t.id]
			hasTag := containsString(cur, tag)
			var addList, remList []string
			switch mode {
			case "add":
				if !hasTag {
					addList = []string{tag}
				}
			case "replace":
				for _, old := range cur {
					if old != tag {
						remList = append(remList, old)
					}
				}
				if !hasTag {
					addList = []string{tag}
				}
			case "remove":
				if hasTag {
					remList = []string{tag}
				}
			}
			if len(addList) > 0 || len(remList) > 0 {
				changes = append(changes, unitChange{
					uid:    t.uid,
					title:  t.title,
					add:    addList,
					remove: remList,
				})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	changeObjs := make([]any, 0, len(changes))
	for _, c := range changes {
		changeObjs = append(changeObjs, pyjson.NewObject(
			"uid", c.uid,
			"title", c.title,
			"add", toAnyStrings(c.add),
			"remove", toAnyStrings(c.remove),
		))
	}
	matched := int64(len(targets))
	changed := int64(len(changes))
	out := pyjson.NewObject(
		"prefix", prefix,
		"branch", branchName(prefix, tag),
		"tag", tag,
		"mode", mode,
		"subtree", req.Subtree,
		"dry_run", req.DryRun,
		"matched", matched,
		"changed", changed,
		"unchanged", matched-changed,
		"units", changed,
		"changes", changeObjs,
	)
	if req.DryRun || len(changes) == 0 {
		return out, nil
	}

	batch := NewBatchID()
	for off := 0; off < len(changes); off += MaxBatchUnits {
		end := min(off+MaxBatchUnits, len(changes))
		items := make([]BatchItem, 0, end-off)
		for _, c := range changes[off:end] {
			items = append(items, BatchItem{
				Ref:        c.uid,
				TagsAdd:    c.add,
				TagsRemove: c.remove,
			})
		}
		if _, err := s.BatchUpdate(ctx, items, batch, actor, who); err != nil {
			return nil, err
		}
	}
	return out.Set("batch", batch), nil
}
