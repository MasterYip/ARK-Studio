// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package resources

import (
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// WithSetupHostLabels (Go only, 2026-11-30) ties the host devices of a
// graph from BuildGraph to their setup host ids and names them as the
// viewer does in Settings › Project › Resources:
//
//   - every host device gets "setup_host_id": the id after "host:", and for
//     the ARK server ("ark") the machine fingerprint the setup records use
//     for it, so "Rename this device" can rename it (POST setup/host);
//   - a device the viewer has named in their own setup layer takes that
//     name (not the automatic "host-<id>"); the ARK server keeps its OS
//     name in "hostname".
//
// Sessions run on the ARK server, so the session lists (Home, Board) show
// the setup name too.  BuildGraph itself stays the Python port.
func WithSetupHostLabels(graph, sources *pyjson.Object, viewer string) *pyjson.Object {
	if graph == nil || sources == nil {
		return graph
	}
	server := orObj(sources.Value("server"))
	fingerprint := pyjson.Str(or(server.Value("fingerprint"), ""))
	legacy := pyjson.Str(or(server.Value("legacy_fingerprint"), ""))
	labels := map[string]string{} // the viewer's names: setup host id -> label
	layers := orObj(sources.Value("layers"))
	for _, r := range iterate(layers.Value("users")) {
		record := mustObj(r)
		if viewer == "" || !pyEq(record.Value("owner"), viewer) {
			continue
		}
		for _, h := range iterate(record.Value("hosts")) {
			host := mustObj(h)
			id := pyjson.Str(or(host.Value("id"), ""))
			label := strings.TrimSpace(pyjson.Str(or(host.Value("label"), "")))
			// The automatic "host-<id>" is no name: the graph's own label stays.
			if id != "" && label != "" && label != "host-"+pytext.Prefix(id, 6) {
				labels[id] = label
			}
		}
	}
	for _, d := range iterate(graph.Value("devices")) {
		device := mustObj(d)
		id := pyjson.Str(or(device.Value("id"), ""))
		hostID := ""
		switch {
		case id == "ark":
			hostID = fingerprint
			if _, ok := labels[hostID]; !ok && legacy != "" {
				if _, named := labels[legacy]; named {
					hostID = legacy
				}
			}
			if hostID != "" {
				device.Set("hostname", device.Value("label"))
			}
		case strings.HasPrefix(id, "host:"):
			hostID = strings.TrimPrefix(id, "host:")
		default:
			continue
		}
		if hostID == "" {
			continue
		}
		device.Set("setup_host_id", hostID)
		if label, ok := labels[hostID]; ok {
			device.Set("label", label)
		}
	}
	return graph
}
