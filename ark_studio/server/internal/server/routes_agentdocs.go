// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"sync"

	apidocs "arkstudio/go/internal/api/agentdocs"
	chatapi "arkstudio/go/internal/api/chat"
)

// The agent docs API lives in internal/api/agentdocs.

// GoOnlyRoutes are routes the frozen Python server does not have (added
// after the 2026-11-15 switch to ark-server).  They are not contract ids:
// `ark-server routes` lists them with a "goonly:" prefix, the contract
// harness skips cases on them against Python, and diffreplay strips their
// additions to /api/agent/v1/interface before comparing with Python
// (tests/python/contract/go_only.py).
var GoOnlyRoutes = append([]PortedRoute{
	{"goonly:exact:/api/agent/v1/docs", "GET,HEAD"},
	{"goonly:prefix:/api/agent/v1/docs/", "GET,HEAD"},
	{"goonly:exact:" + chatapi.PluginChatPath, "POST"}, // routes_chat.go (view plugins' ai:chat)
	needsSeenGoOnly[0],      // project_reviews.go
	needsSeenGoOnly[1],      // project_reviews.go
	needsSeenGoOnly[2],      // project_reviews.go
	needsSeenGoOnly[3],      // project_reviews.go (replies)
	meBoardGoOnly[0],        // myboard.go
	notificationsGoOnly[0],  // notifications.go
	sessionNoticesGoOnly[0], // session_notices.go
	sessionNoticesGoOnly[1],
	mobileGoOnly[0],       // routes_mobile.go
	mobileTunnelGoOnly[0], // mobile_tunnel.go
	mobileTunnelGoOnly[1],
	mobileTunnelGoOnly[2],
	mobileTunnelGoOnly[3],
	mobileTunnelGoOnly[4],
	appManifestGoOnly[0],                             // app_manifest.go
	{"goonly:exact:" + agentMarkersPath, "GET,HEAD"}, // routes_agentmarkers.go
	previewGoOnly[0],                                 // routes_preview.go
	branchRoutesGoOnly[0],                            // routes_branches.go
	branchRoutesGoOnly[1],
	branchRoutesGoOnly[2],
	branchRoutesGoOnly[3],
	branchRoutesGoOnly[4],
	branchRoutesGoOnly[5],
	scheduleRoutesGoOnly[0], // routes_schedules.go
	scheduleRoutesGoOnly[1],
	scheduleRoutesGoOnly[2],
	mobileGoOnly[1], // routes_mobile.go (device merge and stale devices)
	mobileGoOnly[2],
	graphActivityGoOnly[0], // routes_graphactivity.go
	agentAskGoOnly[0],      // routes_agentask.go
	roadmapGoOnly[0],       // routes_roadmap.go
	roadmapGoOnly[1],
	projectMediaGoOnly[0], // projectmedia.go
	projectMediaGoOnly[1],
	projectMediaGoOnly[2],
	projectMediaGoOnly[3],
}, append(append(append(append(desktopRoutesGoOnly, presenceRoutesGoOnly...), append(supportRoutesGoOnly, sessionStartGoOnly...)...), // routes_desktop.go, routes_presence.go, routes_support.go
	append(agentWatchGoOnly, agentConvGoOnly...)...), append(append(append(append(trashRoutesGoOnly, agentRulesGoOnly...), inviteRoutesGoOnly...), mediaThumbGoOnly...), append(append(append(append(append(reviewRoutesGoOnly, importArkGoOnly...), projectMoveGoOnly...), agentLinksGoOnly...), batchRoutesGoOnly...), append(append(append(append(storageRoutesGoOnly, sessionIsolationGoOnly...), resourcesRoutesGoOnly...), promptsGoOnly...), append(append(append(taskSpaceGoOnly, setupStatusGoOnly...), shellRoutesGoOnly...), append(terminalSettingsGoOnly, append(terminalAccountGoOnly, sessionSideAskNotesGoOnly...)...)...)...)...)...)...)...) // routes_agentwatch.go, routes_agentconv.go, routes_trash.go, routes_agentrules.go, routes_invites.go, media_thumb.go, routes_reviews.go, routes_importark.go, routes_agentlinks.go, routes_batch.go, routes_storage.go, routes_resources.go, routes_projectmove.go, routes_taskspace.go, routes_setupstatus.go

const markdownType = apidocs.MarkdownType

// agentDocsGet answers GET/HEAD /api/agent/v1/docs[/{path}] (agent auth was
// checked by the caller).
func (c *reqCtx) agentDocsGet(path string) (bool, error) {
	webDir := ""
	if c.app.Assets != nil {
		webDir = c.app.Assets.Dir
	}
	return apidocs.Get(c, path, webDir)
}

var (
	agentInterfaceOnce sync.Once
	agentInterfaceBody []byte
)

func agentInterfaceEncoded() []byte {
	agentInterfaceOnce.Do(func() { agentInterfaceBody = apidocs.InterfaceWithDocs(staticJSON["skills_interface"]) })
	return agentInterfaceBody
}
