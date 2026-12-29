// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
import ArkCore

/// Central `@MainActor` workspace state store for a signed-in ARK server.
/// Drives all 4 native Default Edition tabs (`Feed`, `Map`, `Messages`, `Me`),
/// Detail views, Quick Dispatch, Token Curve 6-field `/api/me` anti-race sync (T-1072),
/// and Cross-Stage Auto-Approval isolation (T-1060).
@MainActor
public final class WorkspaceStore: ObservableObject {
    public let server: SavedServer
    public let session: AccountSession
    public let deviceId: String
    public let onSessionExpired: () -> Void

    @Published public var board = GlobalBoardSnapshot()
    @Published public var selectedProjectId: String = ""
    @Published public var branches: [String] = []
    @Published public var autoApprovalConfig = AutoApprovalGuard.Config()
    @Published public var autoApprovalRecords: [AutoApprovalGuard.Record] = []
    @Published public var roadmap = RoadmapDocument()
    @Published public var roadmapScope: String = ""
    @Published public var notices: [MessageNoticeItem] = []
    @Published public var sessions: [AgentSessionItem] = []
    @Published public var assistantMessages: [AssistantChatMessage] = []
    @Published public var queueJobs: [QueueJobItem] = []
    @Published public var reviewHistory: [ReviewHistoryItem] = []
    @Published public var bookmarkedUids: Set<String> = []
    @Published public var meDisplayName: String = ""
    @Published public var activePulseScope: String = TokenCurveScale.defaultScope

    @Published public var isLoadingBoard = false
    @Published public var isLoadingMap = false
    @Published public var isLoadingMessages = false
    @Published public var errorMessage: String?
    @Published public var toastMessage: String?

    private var toastTask: Task<Void, Never>?

    public var client: ArkApiClient {
        ArkApiClient(
            baseUrl: server.serverUrl,
            token: session.token,
            deviceId: deviceId,
            targetProject: effectiveProjectId
        )
    }

    public var effectiveProjectId: String {
        if !selectedProjectId.isEmpty { return selectedProjectId }
        if !session.projectId.isEmpty { return session.projectId }
        return board.projects.first?.id ?? ""
    }

    public var effectiveProjectName: String {
        if let p = board.projects.first(where: { $0.id == effectiveProjectId }) {
            return p.name
        }
        return session.projectName.isEmpty ? server.name : session.projectName
    }

    public var displayUserName: String {
        if !meDisplayName.isEmpty { return meDisplayName }
        return session.user.isEmpty ? "ARK" : session.user
    }

    public var totalFeedUnread: Int {
        board.feedItems.filter(\.unread).count
    }

    public var totalMessagesUnread: Int {
        let noticeUnread = notices.filter(\.unread).count
        return max(noticeUnread, board.unreadReplyCount + board.unreadMentionCount + board.unreadWaitingCount)
    }

    public init(
        server: SavedServer,
        session: AccountSession,
        deviceId: String,
        onSessionExpired: @escaping () -> Void
    ) {
        self.server = server
        self.session = session
        self.deviceId = deviceId
        self.onSessionExpired = onSessionExpired
        self.selectedProjectId = session.projectId
        self.meDisplayName = session.user
    }

    public func showToast(_ text: String) {
        toastMessage = text
        toastTask?.cancel()
        toastTask = Task {
            try? await Task.sleep(nanoseconds: 2_800_000_000)
            guard !Task.isCancelled else { return }
            await MainActor.run {
                self.toastMessage = nil
            }
        }
    }

    // MARK: - Data Loading

    public func refreshAll(prefs: ArkAppPreferences, fresh: Bool = false) async {
        isLoadingBoard = true
        errorMessage = nil
        defer { isLoadingBoard = false }

        do {
            async let boardTask = client.getBoard(pulseWindows: TokenCurveScale.mobileScopesCSV, fresh: fresh)
            async let meTask: [String: Any]? = try? client.getMe()

            let snap = try await boardTask
            self.board = snap
            if self.selectedProjectId.isEmpty, let first = snap.projects.first?.id {
                self.selectedProjectId = first
            }

            if let me = await meTask {
                let parsedCurve = TokenCurveScale.CurvePrefs.parse(fromMe: me)
                prefs.curvePrefs = parsedCurve
                if self.activePulseScope == TokenCurveScale.defaultScope {
                    self.activePulseScope = parsedCurve.defaultWindow
                }
                let profile = (me["profile"] as? [String: Any]) ?? me
                let name = WorkspaceParsers.str(profile["display_name"], fallback: WorkspaceParsers.str(profile["username"], fallback: WorkspaceParsers.str(profile["name"])))
                if !name.isEmpty { self.meDisplayName = name }
            }

            let pid = self.effectiveProjectId
            async let aaCfgTask: AutoApprovalGuard.Config? = try? client.getAutoApprovalConfig(projectId: pid)
            async let aaRecTask: [AutoApprovalGuard.Record]? = try? client.getAutoApprovalRecords(projectId: pid)
            async let branchTask: [String]? = try? client.getBranches(projectId: pid)
            async let noticesTask: [MessageNoticeItem]? = try? client.getMessageNotices(projectId: pid)
            async let sessionsTask: [AgentSessionItem]? = try? client.getAgentSessions(projectId: pid)

            if let cfg = await aaCfgTask { self.autoApprovalConfig = cfg }
            if let recs = await aaRecTask { self.autoApprovalRecords = recs }
            if let br = await branchTask { self.branches = br }
            if let n = await noticesTask { self.notices = n }
            if let s = await sessionsTask, !s.isEmpty {
                self.sessions = s
            } else {
                self.sessions = snap.sessions
            }
        } catch let err as ApiError {
            if err.isSignedOut {
                onSessionExpired()
            } else {
                errorMessage = err.message
            }
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    public func refreshMap(scope: String? = nil) async {
        if let scope { roadmapScope = scope }
        isLoadingMap = true
        defer { isLoadingMap = false }
        let pid = effectiveProjectId
        do {
            async let rmTask = client.getRoadmap(projectId: pid, scope: roadmapScope)
            async let brTask: [String]? = try? client.getBranches(projectId: pid)
            self.roadmap = try await rmTask
            if let br = await brTask { self.branches = br }
        } catch {
            // Keep existing roadmap state on transient error
        }
    }

    public func refreshMessages() async {
        isLoadingMessages = true
        defer { isLoadingMessages = false }
        let pid = effectiveProjectId
        async let nTask: [MessageNoticeItem]? = try? client.getMessageNotices(projectId: pid)
        async let sTask: [AgentSessionItem]? = try? client.getAgentSessions(projectId: pid)
        if let n = await nTask { self.notices = n }
        if let s = await sTask { self.sessions = s }
    }

    public func refreshAuxiliary() async {
        let pid = effectiveProjectId
        async let qTask: [QueueJobItem]? = try? client.getQueueJobs(projectId: pid)
        async let hTask: [ReviewHistoryItem]? = try? client.getReviewHistory(projectId: pid)
        if let q = await qTask { self.queueJobs = q }
        if let h = await hTask { self.reviewHistory = h }
    }

    // MARK: - Auto-Approval Cross-Stage Lookup (T-1060)

    public func visibleAutoApprovalRecord(for item: FeedItem) -> AutoApprovalGuard.Record? {
        let match = autoApprovalRecords.first { rec in
            rec.targetRef == item.uid
                && (rec.projectId.isEmpty || item.projectId.isEmpty || rec.projectId == item.projectId)
        }
        guard AutoApprovalGuard.isRecordVisible(match, config: autoApprovalConfig, liveStage: item.liveReviewStage) else {
            return nil
        }
        return match
    }

    public func visibleAutoApprovalRecord(for detail: UnitDetail, projectId: String) -> AutoApprovalGuard.Record? {
        let liveStage = detail.type == "decision"
            ? "decision"
            : AutoApprovalGuard.normalizeReviewStage(detail.reviewKind)
        let match = autoApprovalRecords.first { rec in
            rec.targetRef == detail.uid
                && (rec.projectId.isEmpty || projectId.isEmpty || rec.projectId == projectId)
        }
        guard AutoApprovalGuard.isRecordVisible(match, config: autoApprovalConfig, liveStage: liveStage) else {
            return nil
        }
        return match
    }

    // MARK: - Mutations (Anti-Race Token Curve Sync T-1072, Review Actions, Bookmarks)

    /// Saves or resets (`nil`) the 6-field Token Curve preferences via `PATCH /api/me`.
    /// Updates local prefs & reloads board ONLY inside the server success callback (fixes T-1072 race).
    public func saveTokenCurvePrefs(_ next: TokenCurveScale.CurvePrefs?, prefs: ArkAppPreferences) async throws {
        let effective = next ?? .default
        if session.isReadOnly {
            prefs.curvePrefs = effective
            activePulseScope = effective.defaultWindow
            showToast(NSLocalizedString("setp_saved", comment: ""))
            return
        }
        let updatedMe = try await client.patchMeTokenCurve(next)
        let synced = next == nil ? .default : TokenCurveScale.CurvePrefs.parse(fromMe: updatedMe)
        let finalPrefs = (next != nil && synced == .default && effective != .default) ? effective : synced
        prefs.curvePrefs = finalPrefs
        activePulseScope = finalPrefs.defaultWindow
        showToast(NSLocalizedString("setp_saved", comment: ""))
        await refreshAll(prefs: prefs, fresh: true)
    }

    public func quickApproveOrAccept(item: FeedItem, note: String = "", prefs: ArkAppPreferences) async {
        do {
            if item.targetKind == .reviewGroup {
                try await client.submitReviewGroupDecision(
                    groupId: item.reviewGroupId,
                    projectId: item.projectId,
                    outcome: "accepted",
                    note: note
                )
            } else {
                let nextStatus: String
                let kind: String
                if item.kind == "decision" {
                    nextStatus = "done"
                    kind = "decided"
                } else if item.kind == "approval" {
                    nextStatus = "active"
                    kind = "accepted"
                } else {
                    nextStatus = "done"
                    kind = "accepted"
                }
                try await client.submitUnitAction(
                    uid: item.unitUid.isEmpty ? item.uid : item.unitUid,
                    projectId: item.projectId,
                    commentBody: note,
                    commentKind: kind,
                    nextStatus: nextStatus
                )
            }
            removeFeedItemLocally(item.id)
            showToast("\(NSLocalizedString(item.kind == "approval" ? "needs_approved" : "needs_outcome_accepted", comment: "")) · \(item.uid)")
            await refreshAll(prefs: prefs, fresh: true)
        } catch {
            showToast(error.localizedDescription)
        }
    }

    public func quickSendBack(item: FeedItem, reason: String, prefs: ArkAppPreferences) async {
        do {
            if item.targetKind == .reviewGroup {
                try await client.submitReviewGroupDecision(
                    groupId: item.reviewGroupId,
                    projectId: item.projectId,
                    outcome: "sent_back",
                    note: reason
                )
            } else {
                let nextStatus = item.kind == "approval" ? "open" : "active"
                try await client.submitUnitAction(
                    uid: item.unitUid.isEmpty ? item.uid : item.unitUid,
                    projectId: item.projectId,
                    commentBody: reason,
                    commentKind: "sent_back",
                    nextStatus: nextStatus
                )
            }
            removeFeedItemLocally(item.id)
            showToast("\(NSLocalizedString("needs_outcome_sent_back", comment: "")) · \(item.uid)")
            await refreshAll(prefs: prefs, fresh: true)
        } catch {
            showToast(error.localizedDescription)
        }
    }

    public func markItemSeen(_ item: FeedItem) async {
        guard item.unread else { return }
        try? await client.markSeen(keys: [item.seenKey], projectId: item.projectId)
    }

    public func markAllNoticesRead() async {
        let keys = notices.filter(\.unread).map(\.id)
        if !keys.isEmpty {
            try? await client.markSeen(keys: keys, projectId: effectiveProjectId)
        }
        notices = notices.map {
            MessageNoticeItem(
                id: $0.id, category: $0.category, uid: $0.uid,
                projectId: $0.projectId, projectName: $0.projectName,
                title: $0.title, body: $0.body, author: $0.author, at: $0.at, unread: false
            )
        }
        showToast(NSLocalizedString("simple_msg_all_read_toast", comment: ""))
    }

    public func toggleBookmark(_ uid: String) {
        if bookmarkedUids.contains(uid) {
            bookmarkedUids.remove(uid)
        } else {
            bookmarkedUids.insert(uid)
        }
    }

    private func removeFeedItemLocally(_ id: String) {
        let remaining = board.feedItems.filter { $0.id != id }
        board = GlobalBoardSnapshot(
            projects: board.projects,
            feedItems: remaining,
            sessions: board.sessions,
            gpus: board.gpus,
            devices: board.devices,
            pulseWindows: board.pulseWindows,
            unreadReplyCount: board.unreadReplyCount,
            unreadMentionCount: board.unreadMentionCount,
            unreadWaitingCount: board.unreadWaitingCount
        )
    }
}
