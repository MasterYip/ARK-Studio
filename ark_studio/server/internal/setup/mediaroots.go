// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package setup

import (
	"os"
	"sort"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyos"
)

// mediaRootKinds are the local setup resource kinds whose confirmed paths
// may serve local media attachments.
var mediaRootKinds = map[string]bool{
	"task_space": true,
	"storage":    true,
	"repository": true,
}

func isConfirmedLayer(rec *obj) bool {
	if rec == nil || !pyjson.Truthy(rec.Value("valid")) {
		return false
	}
	return inAny(rec.Value("state"), ReadyStates)
}

func isMediaRootResource(res *obj) bool {
	if res == nil {
		return false
	}
	kind := str(res.Value("kind"))
	if !mediaRootKinds[kind] {
		return false
	}
	if kind == "task_space" && str(get(mapOf(res.Value("details")), "kind")) == "issue-tracker" {
		return false
	}
	return true
}

// ConfirmedMediaRoots returns deduplicated local filesystem roots from
// explicitly confirmed (or verified) setup layers for resources of kind
// task_space, storage, or repository mapped to hostID (following host aliases
// and the legacy server fingerprint). Read-only: never migrates or writes.
func (e *Env) ConfirmedMediaRoots(hostID string) []string {
	if e == nil || e.Project == "" || !pyos.IsDir(e.dir()) {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()

	host := CleanHostID(hostID)
	if host == "" {
		host = MachineFingerprint()
	}
	al := e.aliases()

	type confirmedLayer struct {
		layer, owner string
		record       *obj
	}
	var layers []confirmedLayer
	var projectPolicies *obj

	if data := readJSON(e.projectFile()); data != nil {
		if rec, err := finish(data, "project", "", nil); err == nil && rec != nil {
			projectPolicies = mapOf(get(profileOf(rec), "policies"))
			if isConfirmedLayer(rec) {
				layers = append(layers, confirmedLayer{layer: "project", record: rec})
			}
		}
	}

	usersFolder := join(e.dir(), usersDir)
	if pyos.IsDir(usersFolder) {
		if ents, err := os.ReadDir(usersFolder); err == nil {
			names := make([]string, 0, len(ents))
			for _, ent := range ents {
				n := ent.Name()
				if strings.HasSuffix(n, ".json") || (windows && strings.HasSuffix(strings.ToLower(n), ".json")) {
					names = append(names, n)
				}
			}
			sort.SliceStable(names, func(i, j int) bool {
				if windows {
					return strings.ToLower(names[i]) < strings.ToLower(names[j])
				}
				return names[i] < names[j]
			})
			for _, n := range names {
				data := readJSON(join(usersFolder, n))
				if data == nil {
					continue
				}
				owner := orStr(data.Value("owner"))
				if owner == "" || n != userSlug(owner)+".json" {
					continue
				}
				if rec, err := finish(data, "user", owner, projectPolicies); err == nil && isConfirmedLayer(rec) {
					layers = append(layers, confirmedLayer{layer: "user", owner: owner, record: rec})
				}
			}
		}
	}

	seen := map[string]bool{}
	var out []string
	addPath := func(raw string) {
		cleaned, ok := cleanPrefix(raw)
		if !ok {
			return
		}
		expanded := ExpandPath(cleaned)
		if expanded == "" || seen[expanded] {
			return
		}
		seen[expanded] = true
		out = append(out, expanded)
	}

	confirmedResources := map[string]bool{}
	for _, cl := range layers {
		for _, x := range listOr(get(profileOf(cl.record), "resources")) {
			res := mapOf(x)
			if !isMediaRootResource(res) {
				continue
			}
			key := resourceKey(cl.layer, cl.owner, str(res.Value("id")))
			confirmedResources[key] = true
		}
	}
	for _, cl := range layers {
		for _, x := range listOr(cl.record.Value("locations")) {
			loc := mapOf(x)
			if loc == nil {
				continue
			}
			if !confirmedResources[str(loc.Value("resource"))] {
				continue
			}
			if !al.same(loc.Value("host_id"), host) {
				continue
			}
			addPath(str(loc.Value("path_or_ref")))
		}
	}

	// Legacy 1.0 setup/environment.json fallback (read-only when unmigrated).
	if !pyos.Exists(e.projectFile()) {
		if old := readJSON(join(e.dir(), legacyFile)); old != nil && !isUnreadableRecord(old) {
			if oldProfile, _, _ := NormalizeProfile(mapOf(old.Value("profile"))); oldProfile != nil {
				conf := orMap(mapOf(old.Value("confirmation")))
				if inAny(old.Value("state"), ReadyStates) && get(conf, "digest") == Digest(oldProfile) {
					machine := CleanHostID(old.Value("machine"))
					if machine == "" {
						machine = MachineFingerprint()
					}
					if al.same(machine, host) {
						for _, kind := range []string{"task_space", "storage", "repository"} {
							field := KindFields[kind]
							locKey := locationField[kind]
							for _, x := range listOr(oldProfile.Value(field)) {
								entry := mapOf(x)
								if entry == nil {
									continue
								}
								if kind == "task_space" && str(entry.Value("kind")) == "issue-tracker" {
									continue
								}
								addPath(str(entry.Value(locKey)))
							}
						}
					}
				}
			}
		}
	}
	return out
}
