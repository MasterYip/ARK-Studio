// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import Foundation

/// Authenticated workspace REST methods extending `ArkApiClient` for iOS native Default Edition
/// (parity with Android `ShellActivity`, `SimpleFeedPage`, `SimpleFeedDetailActivity`,
/// `SimpleMapPage`, `SimpleMessagesPage`, `SimpleMePage`, `QuickDispatchSheet`, and `WorkspaceSettingsActivity`).
public extension ArkApiClient {

    // MARK: - Profile & Token Curve Sync (T-1059 / T-1072)

    func getMe() async throws -> [String: Any] {
        let (_, json) = try await requestJSON(method: "GET", path: "/api/me", body: nil)
        return json
    }

    /// Saves or resets (`nil` -> JSON `null`) the 6-field `prefs.token_curve` contract via `PATCH /api/me`.
    /// Callers must update local state inside the success completion to avoid ReadCache races (T-1072).
    func patchMeTokenCurve(_ prefs: TokenCurveScale.CurvePrefs?) async throws -> [String: Any] {
        let payload = TokenCurveScale.patchMePayload(prefs: prefs)
        let (_, json) = try await requestJSON(method: "PATCH", path: "/api/me", body: payload)
        return json
    }

    // MARK: - Global Board & Projects

    func getBoard(pulseWindows: String = TokenCurveScale.mobileScopesCSV, fresh: Bool = false) async throws -> GlobalBoardSnapshot {
        var query: [String] = []
        if !pulseWindows.isEmpty {
            query.append("pulse_window=\(Self.urlEncode(pulseWindows))")
        }
        if fresh {
            query.append("fresh=1")
        }
        let path = query.isEmpty ? "/api/me/board" : "/api/me/board?\(query.joined(separator: "&"))"
        let (_, json) = try await requestJSON(method: "GET", path: path, body: nil)
        return WorkspaceParsers.parseBoard(from: json)
    }

    func getProjects() async throws -> [ProjectInfo] {
        let (_, json) = try await requestJSON(method: "GET", path: "/api/projects", body: nil)
        let raw = (json["projects"] as? [[String: Any]]) ?? []
        return raw.compactMap { p in
            let id = WorkspaceParsers.str(p["id"])
            guard !id.isEmpty else { return nil }
            let archived = (p["archived"] as? Bool) ?? false
            return ProjectInfo(
                id: id,
                name: WorkspaceParsers.str(p["name"], fallback: id),
                archived: archived
            )
        }.filter { !$0.archived }
    }

    func getBranches(projectId: String) async throws -> [String] {
        let client = projectId.isEmpty ? self : forProject(projectId)
        let (_, json) = try await client.requestJSON(method: "GET", path: "/api/project/branches", body: nil)
        var out: [String] = []
        if let list = json["branches"] as? [Any] {
            for item in list {
                if let s = item as? String, !s.isEmpty {
                    out.append(s)
                } else if let obj = item as? [String: Any] {
                    let tag = WorkspaceParsers.str(obj["tag"], fallback: WorkspaceParsers.str(obj["name"]))
                    if !tag.isEmpty { out.append(tag) }
                }
            }
        }
        return out
    }

    // MARK: - Feed, Search, Unit Detail & Review Actions

    func searchUnits(projectId: String, query: String, limit: Int = 40) async throws -> [FeedItem] {
        let client = projectId.isEmpty ? self : forProject(projectId)
        let q = Self.urlEncode(query.trimmingCharacters(in: .whitespacesAndNewlines))
        let path = "/api/units?facets=0&slim=1&limit=\(limit)&sort=updated&q=\(q)"
        let (_, json) = try await client.requestJSON(method: "GET", path: path, body: nil)
        let raw = (json["units"] as? [[String: Any]]) ?? (json["items"] as? [[String: Any]]) ?? []
        return WorkspaceParsers.parseNeedsUnits(raw, defaultKind: "other", projectId: projectId, projectName: "")
    }

    func getUnitDetail(uid: String, projectId: String) async throws -> UnitDetail {
        let client = projectId.isEmpty ? self : forProject(projectId)
        let (_, json) = try await client.requestJSON(method: "GET", path: "/api/units/\(Self.urlEncode(uid))", body: nil)
        return WorkspaceParsers.parseUnitDetail(from: json, fallbackUid: uid)
    }

    func getReviewGroupDetail(groupId: String, projectId: String) async throws -> UnitDetail {
        let client = projectId.isEmpty ? self : forProject(projectId)
        let (_, json) = try await client.requestJSON(method: "GET", path: "/api/reviews/\(Self.urlEncode(groupId))", body: nil)
        return WorkspaceParsers.parseReviewGroupDetail(from: json, fallbackId: groupId)
    }

    func submitUnitAction(
        uid: String,
        projectId: String,
        commentBody: String?,
        commentKind: String,
        nextStatus: String?
    ) async throws {
        let client = projectId.isEmpty ? self : forProject(projectId)
        let basePath = "/api/units/\(Self.urlEncode(uid))"
        if let text = commentBody?.trimmingCharacters(in: .whitespacesAndNewlines), !text.isEmpty {
            _ = try await client.requestJSON(
                method: "POST",
                path: "\(basePath)/comments",
                body: ["body": text, "kind": commentKind]
            )
        }
        if let nextStatus, !nextStatus.isEmpty {
            _ = try await client.requestJSON(
                method: "PATCH",
                path: basePath,
                body: ["status": nextStatus]
            )
        }
    }

    func submitReviewGroupDecision(
        groupId: String,
        projectId: String,
        outcome: String,
        note: String?
    ) async throws {
        let client = projectId.isEmpty ? self : forProject(projectId)
        var body: [String: Any] = ["outcome": outcome]
        if let note = note?.trimmingCharacters(in: .whitespacesAndNewlines), !note.isEmpty {
            body["note"] = note
        }
        _ = try await client.requestJSON(
            method: "POST",
            path: "/api/reviews/\(Self.urlEncode(groupId))/decide",
            body: body
        )
    }

    func postComment(uid: String, projectId: String, body: String, replyTo: Int? = nil) async throws {
        let client = projectId.isEmpty ? self : forProject(projectId)
        var payload: [String: Any] = ["body": body]
        if let replyTo { payload["reply_to"] = replyTo }
        _ = try await client.requestJSON(
            method: "POST",
            path: "/api/units/\(Self.urlEncode(uid))/comments",
            body: payload
        )
    }

    func resolveComment(uid: String, commentId: Int, projectId: String) async throws {
        let client = projectId.isEmpty ? self : forProject(projectId)
        _ = try await client.requestJSON(
            method: "POST",
            path: "/api/units/\(Self.urlEncode(uid))/comments/\(commentId)/resolve",
            body: [:]
        )
    }

    func markSeen(keys: [String], projectId: String = "") async throws {
        guard !keys.isEmpty else { return }
        let client = projectId.isEmpty ? self : forProject(projectId)
        _ = try await client.requestJSON(
            method: "POST",
            path: "/api/needs/seen",
            body: ["items": keys, "opened": keys]
        )
    }

    // MARK: - Auto-Approval Config & Records (T-1060)

    func getAutoApprovalConfig(projectId: String) async throws -> AutoApprovalGuard.Config {
        let client = projectId.isEmpty ? self : forProject(projectId)
        let (_, json) = try await client.requestJSON(method: "GET", path: "/api/auto-approval/config", body: nil)
        return AutoApprovalGuard.Config.parse(from: json)
    }

    func getAutoApprovalRecords(projectId: String, limit: Int = 40) async throws -> [AutoApprovalGuard.Record] {
        let client = projectId.isEmpty ? self : forProject(projectId)
        let (_, json) = try await client.requestJSON(
            method: "GET",
            path: "/api/auto-approval/records?limit=\(limit)",
            body: nil
        )
        let raw = (json["records"] as? [[String: Any]]) ?? (json["items"] as? [[String: Any]]) ?? []
        return raw.compactMap { AutoApprovalGuard.Record.parse(from: $0) }
    }

    // MARK: - Roadmap & Force Graph

    func getRoadmap(projectId: String, scope: String = "") async throws -> RoadmapDocument {
        let client = projectId.isEmpty ? self : forProject(projectId)
        let path = scope.isEmpty
            ? "/api/project/roadmap"
            : "/api/project/roadmap?scope=\(Self.urlEncode(scope))"
        let (_, json) = try await client.requestJSON(method: "GET", path: path, body: nil)
        return WorkspaceParsers.parseRoadmap(from: json)
    }

    func getGraphSnapshotData(projectId: String) async throws -> Data {
        let client = projectId.isEmpty ? self : forProject(projectId)
        let (_, data) = try await client.requestData(
            method: "GET",
            path: "/api/graph/snapshot?bodies=0",
            body: nil,
            includeToken: true
        )
        return data
    }

    // MARK: - Messages, Sessions, Assistant & Quick Dispatch

    func getAgentSessions(projectId: String) async throws -> [AgentSessionItem] {
        let client = projectId.isEmpty ? self : forProject(projectId)
        let (_, json) = try await client.requestJSON(method: "GET", path: "/api/agent-sessions", body: nil)
        var out = WorkspaceParsers.parseSessions(json["sessions"] ?? json["items"], projectId: projectId, projectName: "", isExternal: false)
        let ext = WorkspaceParsers.parseSessions(json["external"] ?? json["external_agents"], projectId: projectId, projectName: "", isExternal: true)
        out.append(contentsOf: ext)
        return out
    }

    func getAgentSessionTranscript(sessionId: String, projectId: String) async throws -> [SessionTranscriptItem] {
        let client = projectId.isEmpty ? self : forProject(projectId)
        let (_, json) = try await client.requestJSON(
            method: "GET",
            path: "/api/agent-sessions/\(Self.urlEncode(sessionId))/transcript?tail=80",
            body: nil
        )
        let raw = (json["items"] as? [[String: Any]])
            ?? (json["messages"] as? [[String: Any]])
            ?? (json["transcript"] as? [[String: Any]])
            ?? ((json["session"] as? [String: Any])?["messages"] as? [[String: Any]])
            ?? []
        return raw.enumerated().compactMap { idx, m in
            let body = WorkspaceParsers.str(m["text"], fallback: WorkspaceParsers.str(m["body"], fallback: WorkspaceParsers.str(m["content"])))
            guard !body.isEmpty else { return nil }
            return SessionTranscriptItem(
                id: WorkspaceParsers.str(m["id"], fallback: "m_\(idx)"),
                role: WorkspaceParsers.str(m["role"], fallback: WorkspaceParsers.str(m["kind"], fallback: WorkspaceParsers.str(m["from"], fallback: "assistant"))),
                body: body,
                at: WorkspaceParsers.str(m["at"], fallback: WorkspaceParsers.str(m["created_at"]))
            )
        }
    }

    func sendSessionMessage(sessionId: String, projectId: String, body: String) async throws {
        let client = projectId.isEmpty ? self : forProject(projectId)
        do {
            _ = try await client.requestJSON(
                method: "POST",
                path: "/api/agent-sessions/\(Self.urlEncode(sessionId))/steer",
                body: ["text": body, "message": body, "mode": "queue"]
            )
        } catch let error as ApiError where error.status == 400 || error.status == 409 {
            _ = try await client.requestJSON(
                method: "POST",
                path: "/api/agent-sessions/\(Self.urlEncode(sessionId))/continue",
                body: ["text": body, "message": body]
            )
        }
    }

    func getMessageNotices(projectId: String = "") async throws -> [MessageNoticeItem] {
        let client = projectId.isEmpty ? self : forProject(projectId)
        let (_, json) = try await client.requestJSON(method: "GET", path: "/api/agent-sessions/notices", body: nil)
        let raw = (json["notices"] as? [[String: Any]]) ?? (json["items"] as? [[String: Any]]) ?? []
        return raw.enumerated().map { idx, n in
            MessageNoticeItem(
                id: WorkspaceParsers.str(n["id"], fallback: "n_\(idx)"),
                category: WorkspaceParsers.str(n["category"], fallback: WorkspaceParsers.str(n["kind"], fallback: "reply")),
                uid: WorkspaceParsers.str(n["uid"], fallback: WorkspaceParsers.str(n["unit"])),
                projectId: WorkspaceParsers.str(n["project_id"], fallback: projectId),
                projectName: WorkspaceParsers.str(n["project_name"]),
                title: WorkspaceParsers.str(n["title"], fallback: WorkspaceParsers.str(n["summary"], fallback: "Notice")),
                body: WorkspaceParsers.str(n["body"], fallback: WorkspaceParsers.str(n["summary"])),
                author: WorkspaceParsers.displayAuthor(WorkspaceParsers.str(n["author"], fallback: WorkspaceParsers.str(n["from"]))),
                at: WorkspaceParsers.str(n["at"], fallback: WorkspaceParsers.str(n["created_at"])),
                unread: (n["unread"] as? Bool) ?? false
            )
        }
    }

    func getAssistantMessages(projectId: String) async throws -> [AssistantChatMessage] {
        let client = projectId.isEmpty ? self : forProject(projectId)
        let (_, json) = try await client.requestJSON(method: "GET", path: "/api/chat?limit=40", body: nil)
        let raw = (json["messages"] as? [[String: Any]]) ?? (json["items"] as? [[String: Any]]) ?? []
        return raw.enumerated().compactMap { idx, m in
            let text = WorkspaceParsers.str(m["content"], fallback: WorkspaceParsers.str(m["text"], fallback: WorkspaceParsers.str(m["body"])))
            guard !text.isEmpty else { return nil }
            return AssistantChatMessage(
                id: WorkspaceParsers.str(m["id"], fallback: "a_\(idx)"),
                role: WorkspaceParsers.str(m["role"], fallback: "assistant"),
                text: text,
                at: WorkspaceParsers.str(m["created_at"], fallback: WorkspaceParsers.str(m["at"]))
            )
        }
    }

    func sendAssistantMessage(projectId: String, text: String) async throws -> AssistantChatMessage? {
        let client = projectId.isEmpty ? self : forProject(projectId)
        let (_, json) = try await client.requestJSON(
            method: "POST",
            path: "/api/chat",
            body: ["message": text]
        )
        let reply = WorkspaceParsers.str(
            json["reply"],
            fallback: WorkspaceParsers.str(
                json["content"],
                fallback: WorkspaceParsers.str((json["message"] as? [String: Any])?["content"])
            )
        )
        guard !reply.isEmpty else { return nil }
        return AssistantChatMessage(id: UUID().uuidString, role: "assistant", text: reply, at: ISO8601DateFormatter().string(from: Date()))
    }

    func createAndDispatch(
        projectId: String,
        unitType: String,
        title: String,
        body: String,
        tags: [String],
        sessionId: String?
    ) async throws -> String {
        let client = projectId.isEmpty ? self : forProject(projectId)
        if let sid = sessionId, !sid.isEmpty {
            let payload: [String: Any] = [
                "create": [
                    "type": unitType,
                    "title": title,
                    "body": body,
                    "status": "open",
                    "importance": "p2",
                    "tags": tags,
                ],
                "session_id": sid,
                "mode": "wake",
            ]
            let (_, json) = try await client.requestJSON(method: "POST", path: "/api/task-handoff", body: payload)
            if let uid = (json["unit"] as? [String: Any])?["uid"] as? String {
                return uid
            }
            return WorkspaceParsers.str(json["uid"], fallback: "OK")
        } else {
            let payload: [String: Any] = [
                "type": unitType,
                "title": title,
                "body": body,
                "status": "open",
                "importance": "p2",
                "tags": tags,
            ]
            let (_, json) = try await client.requestJSON(method: "POST", path: "/api/units", body: payload)
            return WorkspaceParsers.str((json["unit"] as? [String: Any])?["uid"], fallback: WorkspaceParsers.str(json["uid"], fallback: "OK"))
        }
    }

    // MARK: - Queue, Review History, Bookmarks & Binary Media

    func getQueueJobs(projectId: String) async throws -> [QueueJobItem] {
        let client = projectId.isEmpty ? self : forProject(projectId)
        let (_, json) = try await client.requestJSON(method: "GET", path: "/api/gpu/dashboard", body: nil)
        let raw = (json["jobs"] as? [[String: Any]]) ?? []
        return raw.enumerated().map { idx, j in
            QueueJobItem(
                id: WorkspaceParsers.str(j["id"], fallback: "job_\(idx)"),
                title: WorkspaceParsers.str(j["title"], fallback: WorkspaceParsers.str(j["command"], fallback: "Job \(idx)")),
                status: WorkspaceParsers.str(j["status"], fallback: "queued"),
                host: WorkspaceParsers.str(j["host"], fallback: WorkspaceParsers.str(j["server"])),
                updatedAt: WorkspaceParsers.str(j["updated_at"], fallback: WorkspaceParsers.str(j["created_at"]))
            )
        }
    }

    func getReviewHistory(projectId: String = "") async throws -> [ReviewHistoryItem] {
        let client = projectId.isEmpty ? self : forProject(projectId)
        let (_, json) = try await client.requestJSON(method: "GET", path: "/api/needs/history", body: nil)
        let raw = (json["items"] as? [[String: Any]]) ?? (json["history"] as? [[String: Any]]) ?? []
        return raw.enumerated().map { idx, h in
            ReviewHistoryItem(
                id: WorkspaceParsers.str(h["id"], fallback: "hist_\(idx)"),
                uid: WorkspaceParsers.str(h["uid"]),
                title: WorkspaceParsers.str(h["title"], fallback: WorkspaceParsers.str(h["uid"])),
                projectId: WorkspaceParsers.str(h["project_id"], fallback: projectId),
                projectName: WorkspaceParsers.str(h["project_name"]),
                outcome: WorkspaceParsers.str(h["outcome"], fallback: WorkspaceParsers.str(h["state"], fallback: WorkspaceParsers.str(h["status"]))),
                reviewKind: WorkspaceParsers.str(h["review_kind"]),
                actor: WorkspaceParsers.displayAuthor(WorkspaceParsers.str(h["who_label"], fallback: WorkspaceParsers.str(h["who"]))),
                at: WorkspaceParsers.str(h["outcome_at"], fallback: WorkspaceParsers.str(h["action_at"], fallback: WorkspaceParsers.str(h["at"])))
            )
        }
    }

    /// Fetches authenticated binary data (images, PDFs, HTML attachments) from a same-origin path.
    func fetchData(pathOrUrl: String) async throws -> Data {
        let trimmed = pathOrUrl.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.hasPrefix("http://") || trimmed.hasPrefix("https://") {
            guard PairingLink.sameOrigin(baseUrl, trimmed), let parsed = URL(string: trimmed) else {
                throw ApiError(status: 0, code: "OFF_ORIGIN", message: "Refusing to send device token off-origin.")
            }
            let relative = parsed.path + (parsed.query.map { "?\($0)" } ?? "")
            let (_, data) = try await requestData(method: "GET", path: relative, body: nil, includeToken: true)
            return data
        }
        let (_, data) = try await requestData(method: "GET", path: trimmed, body: nil, includeToken: true)
        return data
    }
}
