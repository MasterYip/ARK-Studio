// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package remoteworker

import (
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var derivedWorkerIDRe = regexp.MustCompile(`^(pc-[a-zA-Z0-9]+)-[0-9a-f]{6}$`)

// GroupedWorker merges legacy per-directory worker connections belonging to
// the same physical computer (matching web/js/deploy-command-model.js:groupTunnelDevices).
type GroupedWorker struct {
	Primary             WorkerInfo
	Members             []WorkerInfo
	Online              bool
	ActiveJobs          int
	SyncedFiles         int
	AllowExec           bool
	AllowUnrestrictedFS bool
	AllOnlineReadOnly   bool
	Roots               []string
	WorkRoots           []string
	MemberIDs           []string
	OfflineIDs          []string
	LegacyIDs           []string
	CapabilitiesList    []string
	LastSeenAt          string
	HighestVersion      string
}

func SameOwnerOS(a, b WorkerInfo) bool {
	ao, bo := strings.TrimSpace(a.Owner), strings.TrimSpace(b.Owner)
	as, bs := strings.ToLower(strings.TrimSpace(a.OS)), strings.ToLower(strings.TrimSpace(b.OS))
	return ao != "" && bo != "" && ao == bo && as != "" && bs != "" && as == bs
}

func SameDerivedIdentity(a, b WorkerInfo) bool {
	an, bn := strings.TrimSpace(a.Name), strings.TrimSpace(b.Name)
	return SameOwnerOS(a, b) && an != "" && an == bn
}

func LatestTimestamp(candidates ...string) string {
	var bestStr string
	var bestTime time.Time
	hasBest := false
	for _, raw := range candidates {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if ts, err := time.Parse(time.RFC3339Nano, s); err == nil {
			if !hasBest || ts.After(bestTime) {
				bestTime = ts
				bestStr = s
				hasBest = true
			}
			continue
		}
		if !hasBest || s > bestStr {
			bestStr = s
			hasBest = true
		}
	}
	return bestStr
}

func compareClientVersion(a, b string) int {
	pa := strings.Split(strings.TrimPrefix(strings.TrimSpace(a), "v"), ".")
	pb := strings.Split(strings.TrimPrefix(strings.TrimSpace(b), "v"), ".")
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		var ia, ib int
		if i < len(pa) {
			ia, _ = strconv.Atoi(strings.SplitN(pa[i], "-", 2)[0])
		}
		if i < len(pb) {
			ib, _ = strconv.Atoi(strings.SplitN(pb[i], "-", 2)[0])
		}
		if ia != ib {
			if ia < ib {
				return -1
			}
			return 1
		}
	}
	return 0
}

// GroupWorkers collapses legacy derived worker IDs (pc-<base>-<hex6>) and
// explicit LegacyIDs links into one GroupedWorker per physical computer.
// Named suffixes (e.g. pc-xxx-backup) and mismatched owner/OS remain separate.
func GroupWorkers(workers []WorkerInfo) []GroupedWorker {
	byID := make(map[string]WorkerInfo, len(workers))
	order := make([]string, 0, len(workers))
	for _, w := range workers {
		id := strings.TrimSpace(w.ID)
		if id == "" {
			continue
		}
		if _, exists := byID[id]; !exists {
			byID[id] = w
			order = append(order, id)
		}
	}
	if len(order) == 0 {
		return nil
	}

	explicitTarget := map[string]string{}
	for _, pid := range order {
		p := byID[pid]
		for _, rawLid := range p.LegacyIDs {
			lid := strings.TrimSpace(rawLid)
			if lid == "" || lid == pid {
				continue
			}
			child, ok := byID[lid]
			if !ok || !SameOwnerOS(child, p) {
				continue
			}
			cur, hasCur := explicitTarget[lid]
			if !hasCur || (!byID[cur].Online && p.Online) {
				explicitTarget[lid] = pid
			}
		}
	}
	resolveExplicit := func(id string) string {
		cur := id
		seen := map[string]bool{}
		for !seen[cur] {
			seen[cur] = true
			next, ok := explicitTarget[cur]
			if !ok {
				break
			}
			cur = next
		}
		return cur
	}

	groupOrder := []string{}
	groups := map[string][]WorkerInfo{}
	push := func(key string, w WorkerInfo) {
		if _, ok := groups[key]; !ok {
			groupOrder = append(groupOrder, key)
		}
		groups[key] = append(groups[key], w)
	}
	for _, id := range order {
		w := byID[id]
		if _, linked := explicitTarget[id]; linked {
			push("id:"+resolveExplicit(id), w)
			continue
		}
		if m := derivedWorkerIDRe.FindStringSubmatch(id); m != nil {
			base := m[1]
			if baseW, ok := byID[base]; ok && SameDerivedIdentity(baseW, w) {
				push("id:"+resolveExplicit(base), w)
				continue
			}
			push("prefix:"+base+"|"+strings.TrimSpace(w.Owner)+"|"+strings.TrimSpace(w.Name)+"|"+strings.ToLower(strings.TrimSpace(w.OS)), w)
			continue
		}
		push("id:"+resolveExplicit(id), w)
	}

	out := make([]GroupedWorker, 0, len(groupOrder))
	for _, key := range groupOrder {
		members := groups[key]
		primary := members[0]
		for _, m := range members {
			isCanonical := !derivedWorkerIDRe.MatchString(m.ID)
			primaryCanonical := !derivedWorkerIDRe.MatchString(primary.ID)
			if isCanonical && !primaryCanonical {
				primary = m
			} else if isCanonical == primaryCanonical && m.Online && !primary.Online {
				primary = m
			}
		}
		gw := GroupedWorker{Primary: primary, Members: members}
		rootSeen := map[string]bool{}
		workRootSeen := map[string]bool{}
		capSeen := map[string]bool{}
		legacySeen := map[string]bool{}
		times := make([]string, 0, len(members)*3)
		onlineCount := 0
		onlineReadOnlyCount := 0
		for _, m := range members {
			gw.MemberIDs = append(gw.MemberIDs, m.ID)
			if !m.Online {
				gw.OfflineIDs = append(gw.OfflineIDs, m.ID)
			}
			if m.ID != primary.ID && !legacySeen[m.ID] {
				legacySeen[m.ID] = true
				gw.LegacyIDs = append(gw.LegacyIDs, m.ID)
			}
			for _, lid := range m.LegacyIDs {
				lid = strings.TrimSpace(lid)
				if lid != "" && lid != primary.ID && !legacySeen[lid] {
					legacySeen[lid] = true
					gw.LegacyIDs = append(gw.LegacyIDs, lid)
				}
			}
			if m.Online {
				gw.Online = true
				onlineCount++
				if m.ReadOnly {
					onlineReadOnlyCount++
				}
				if m.AllowExec {
					gw.AllowExec = true
				}
				if m.AllowUnrestrictedFS {
					gw.AllowUnrestrictedFS = true
				}
			}
			gw.ActiveJobs += m.ActiveJobs
			gw.SyncedFiles += m.SyncedFiles
			if rn := strings.TrimSpace(m.RootName); rn != "" && !rootSeen[rn] {
				rootSeen[rn] = true
				gw.Roots = append(gw.Roots, rn)
			}
			if m.Capabilities != nil {
				for _, wr := range m.Capabilities.WorkRoots {
					wr = strings.TrimSpace(wr)
					if wr != "" && !workRootSeen[wr] {
						workRootSeen[wr] = true
						gw.WorkRoots = append(gw.WorkRoots, wr)
					}
				}
			}
			for _, c := range m.CapabilitiesList {
				c = strings.TrimSpace(c)
				if c != "" && !capSeen[c] {
					capSeen[c] = true
					gw.CapabilitiesList = append(gw.CapabilitiesList, c)
				}
			}
			if cv := strings.TrimSpace(m.ClientVersion); cv != "" && (gw.HighestVersion == "" || compareClientVersion(cv, gw.HighestVersion) > 0) {
				gw.HighestVersion = cv
			}
			times = append(times, m.LastSeenAt, m.LastSyncAt, m.ConnectedAt)
		}
		if onlineCount == 0 {
			gw.AllowExec = primary.AllowExec
			gw.AllowUnrestrictedFS = primary.AllowUnrestrictedFS
			gw.AllOnlineReadOnly = primary.ReadOnly
		} else {
			gw.AllOnlineReadOnly = onlineReadOnlyCount == onlineCount
		}
		sort.Strings(gw.CapabilitiesList)
		gw.LastSeenAt = LatestTimestamp(times...)
		out = append(out, gw)
	}
	return out
}

// GroupForID returns the grouped physical computer containing id.
func GroupForID(workers []WorkerInfo, id string) (GroupedWorker, bool) {
	target := strings.TrimSpace(id)
	if target == "" {
		return GroupedWorker{}, false
	}
	for _, gw := range GroupWorkers(workers) {
		for _, mid := range gw.MemberIDs {
			if mid == target {
				return gw, true
			}
		}
	}
	return GroupedWorker{}, false
}

// ToWorkerInfo returns a merged public WorkerInfo representing the group.
func (gw GroupedWorker) ToWorkerInfo() WorkerInfo {
	info := gw.Primary
	info.Online = gw.Online
	info.ActiveJobs = gw.ActiveJobs
	info.SyncedFiles = gw.SyncedFiles
	info.AllowExec = gw.AllowExec
	info.AllowUnrestrictedFS = gw.AllowUnrestrictedFS
	info.ReadOnly = gw.AllOnlineReadOnly
	info.LastSeenAt = gw.LastSeenAt
	if gw.HighestVersion != "" {
		info.ClientVersion = gw.HighestVersion
	}
	if len(gw.LegacyIDs) > 0 {
		info.LegacyIDs = append([]string(nil), gw.LegacyIDs...)
	}
	if len(gw.CapabilitiesList) > 0 {
		info.CapabilitiesList = append([]string(nil), gw.CapabilitiesList...)
	}
	if len(gw.WorkRoots) > 0 {
		var caps ComputeCapabilities
		if info.Capabilities != nil {
			caps = *info.Capabilities
		}
		caps.WorkRoots = append([]string(nil), gw.WorkRoots...)
		info.Capabilities = &caps
	}
	return info
}

func normCrossOSPath(p, osName string) string {
	s := strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	for strings.Contains(s, "//") && !strings.HasPrefix(s, "//") {
		s = strings.ReplaceAll(s, "//", "/")
	}
	if len(s) > 1 {
		s = strings.TrimRight(s, "/")
	}
	if strings.EqualFold(strings.TrimSpace(osName), "windows") {
		s = strings.ToLower(s)
	}
	return s
}

func crossOSWithinRoot(target, root, osName string) bool {
	t := normCrossOSPath(target, osName)
	r := normCrossOSPath(root, osName)
	if t == "" || r == "" {
		return false
	}
	if t == r {
		return true
	}
	if strings.HasSuffix(r, "/") {
		return strings.HasPrefix(t, r)
	}
	return strings.HasPrefix(t, r+"/")
}

// WorkerCoversPath reports whether w's configured work_roots explicitly cover rawPath.
func WorkerCoversPath(w WorkerInfo, rawPath string) bool {
	p := strings.TrimSpace(rawPath)
	if p == "" || p == "." {
		return true
	}
	if w.Capabilities == nil {
		return false
	}
	// Relative paths resolve against the worker's own root directory.
	if !strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "\\") && !strings.HasPrefix(p, "~") &&
		!(len(p) >= 2 && p[1] == ':') && !filepath.IsAbs(p) {
		return true
	}
	for _, root := range w.Capabilities.WorkRoots {
		if crossOSWithinRoot(p, root, w.OS) {
			return true
		}
	}
	return false
}

// ResolveExecTarget picks the best online sibling allowed to run exec/jobs.
// It prefers a sibling whose work_roots cover cwd, then requestedID, then any
// online sibling with AllowExec=true. Returns requestedID when none qualify.
func ResolveExecTarget(gw GroupedWorker, requestedID, cwd string, allowed func(string) bool) string {
	eligible := func(m WorkerInfo) bool {
		return m.Online && m.AllowExec && (allowed == nil || allowed(m.ID))
	}
	if strings.TrimSpace(cwd) != "" {
		for _, m := range gw.Members {
			if eligible(m) && WorkerCoversPath(m, cwd) {
				return m.ID
			}
		}
		for _, m := range gw.Members {
			if eligible(m) && m.AllowUnrestrictedFS {
				return m.ID
			}
		}
	}
	for _, m := range gw.Members {
		if m.ID == requestedID && eligible(m) {
			return m.ID
		}
	}
	for _, m := range gw.Members {
		if eligible(m) {
			return m.ID
		}
	}
	return requestedID
}

// ResolveFSTarget picks the best online sibling for a structured /fs RPC.
// Explicit work_roots matches take priority over AllowUnrestrictedFS fallback.
func ResolveFSTarget(gw GroupedWorker, requestedID, rawPath string, write bool, allowed func(string) bool) string {
	eligible := func(m WorkerInfo) bool {
		return m.Online && (!write || !m.ReadOnly) && (allowed == nil || allowed(m.ID))
	}
	for _, m := range gw.Members {
		if m.ID == requestedID && eligible(m) && WorkerCoversPath(m, rawPath) {
			return m.ID
		}
	}
	for _, m := range gw.Members {
		if eligible(m) && WorkerCoversPath(m, rawPath) {
			return m.ID
		}
	}
	for _, m := range gw.Members {
		if m.ID == requestedID && eligible(m) && m.AllowUnrestrictedFS {
			return m.ID
		}
	}
	for _, m := range gw.Members {
		if eligible(m) && m.AllowUnrestrictedFS {
			return m.ID
		}
	}
	return requestedID
}
