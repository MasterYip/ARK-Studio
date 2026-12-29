// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import Foundation

/// Pure-Swift workspace models synced with ARK Studio Go server & Android Simple Mode.
public struct ProjectInfo: Identifiable, Equatable, Sendable {
    public let id: String
    public let name: String
    public let itemCount: Int
    public let unreadCount: Int
    public let runningAgents: Int
    public let archived: Bool

    public init(
        id: String,
        name: String,
        itemCount: Int = 0,
        unreadCount: Int = 0,
        runningAgents: Int = 0,
        archived: Bool = false
    ) {
        self.id = id
        self.name = name.isEmpty ? id : name
        self.itemCount = max(0, itemCount)
        self.unreadCount = max(0, unreadCount)
        self.runningAgents = max(0, runningAgents)
        self.archived = archived
    }
}

public struct FeedMediaRef: Identifiable, Equatable, Sendable {
    public var id: String { "\(mediaId)_\(url)" }
    public let url: String
    public let thumbUrl: String
    public let caption: String
    public let isVideo: Bool
    public let mediaId: Int64
    public let isNew: Bool

    public init(
        url: String,
        thumbUrl: String = "",
        caption: String = "",
        isVideo: Bool = false,
        mediaId: Int64 = 0,
        isNew: Bool = false
    ) {
        self.url = url.trimmingCharacters(in: .whitespacesAndNewlines)
        self.thumbUrl = thumbUrl.isEmpty ? self.url : thumbUrl.trimmingCharacters(in: .whitespacesAndNewlines)
        self.caption = caption.trimmingCharacters(in: .whitespacesAndNewlines)
        self.isVideo = isVideo
        self.mediaId = mediaId
        self.isNew = isNew
    }
}

public struct FeedItem: Identifiable, Equatable, Sendable {
    public enum TargetKind: String, Sendable {
        case unit
        case reviewGroup
        case session
        case previewOnly
    }

    public var id: String { "\(projectId)|\(targetKind.rawValue)|\(uid)" }
    public let uid: String
    public let targetKind: TargetKind
    public let unitUid: String
    public let reviewGroupId: String
    public let sessionId: String
    public let projectId: String
    public let projectName: String
    public let title: String
    public let reviewNote: String
    public let bodyText: String
    public let excerpt: String
    /// Normalized kind: `approval`, `acceptance`, `decision`, `assigned`, `question`, `reply`, `mention`, `session`, `other`.
    public let kind: String
    public let reviewKind: String
    public let unitType: String
    public let status: String
    public let unread: Bool
    public let media: [FeedMediaRef]
    public let authorLabel: String
    public let authorSessionId: String
    public let authorIsAgent: Bool
    public let updatedAt: String
    public let commentCount: Int
    public let round: Int
    public let importance: String
    public let branches: [String]
    public let blocked: Bool
    public let overdue: Bool
    public let pendingCount: Int
    public let bookmarked: Bool
    public let decisionOptions: [String]
    public let seenKey: String

    public var isCriticalImportance: Bool {
        let up = importance.uppercased()
        return up == "P0" || up == "CRITICAL"
    }

    public var isHighImportance: Bool {
        let up = importance.uppercased()
        return up == "P1" || up == "HIGH"
    }

    public var liveReviewStage: String {
        if kind == "decision" || unitType == "decision" { return "decision" }
        let rk = AutoApprovalGuard.normalizeReviewStage(reviewKind)
        if !rk.isEmpty { return rk }
        return AutoApprovalGuard.normalizeReviewStage(kind)
    }

    public init(
        uid: String,
        targetKind: TargetKind,
        unitUid: String = "",
        reviewGroupId: String = "",
        sessionId: String = "",
        projectId: String = "",
        projectName: String = "",
        title: String,
        reviewNote: String = "",
        bodyText: String = "",
        excerpt: String = "",
        kind: String = "acceptance",
        reviewKind: String = "",
        unitType: String = "task",
        status: String = "review",
        unread: Bool = false,
        media: [FeedMediaRef] = [],
        authorLabel: String = "ARK",
        authorSessionId: String = "",
        authorIsAgent: Bool = true,
        updatedAt: String = "",
        commentCount: Int = 0,
        round: Int = 1,
        importance: String = "P2",
        branches: [String] = [],
        blocked: Bool = false,
        overdue: Bool = false,
        pendingCount: Int = 0,
        bookmarked: Bool = false,
        decisionOptions: [String] = [],
        seenKey: String = ""
    ) {
        self.uid = uid
        self.targetKind = targetKind
        self.unitUid = unitUid
        self.reviewGroupId = reviewGroupId
        self.sessionId = sessionId
        self.projectId = projectId
        self.projectName = projectName
        self.title = title
        self.reviewNote = reviewNote
        self.bodyText = bodyText
        self.excerpt = excerpt
        self.kind = kind
        self.reviewKind = reviewKind
        self.unitType = unitType
        self.status = status
        self.unread = unread
        self.media = media
        self.authorLabel = authorLabel.isEmpty ? "ARK" : authorLabel
        self.authorSessionId = authorSessionId
        self.authorIsAgent = authorIsAgent
        self.updatedAt = updatedAt
        self.commentCount = max(0, commentCount)
        self.round = max(1, round)
        self.importance = importance
        self.branches = branches
        self.blocked = blocked
        self.overdue = overdue
        self.pendingCount = max(0, pendingCount)
        self.bookmarked = bookmarked
        self.decisionOptions = decisionOptions
        self.seenKey = seenKey.isEmpty ? uid : seenKey
    }
}

public struct UnitComment: Identifiable, Equatable, Sendable {
    public let id: Int
    public let author: String
    public let authorKind: String
    public let kind: String
    public let body: String
    public let createdAt: String
    public let replyTo: Int?
    public let resolved: Bool

    public init(
        id: Int,
        author: String,
        authorKind: String = "user",
        kind: String = "comment",
        body: String,
        createdAt: String = "",
        replyTo: Int? = nil,
        resolved: Bool = false
    ) {
        self.id = id
        self.author = author
        self.authorKind = authorKind
        self.kind = kind
        self.body = body
        self.createdAt = createdAt
        self.replyTo = replyTo
        self.resolved = resolved
    }
}

public struct AttachmentRef: Identifiable, Equatable, Sendable {
    public var id: String { "\(url)|\(filename)" }
    public let filename: String
    public let url: String
    public let kind: String
    public let caption: String

    public var isPDF: Bool {
        kind.lowercased() == "pdf" || filename.lowercased().hasSuffix(".pdf")
    }

    public var isHTML: Bool {
        let lower = filename.lowercased()
        return kind.lowercased() == "html" || lower.hasSuffix(".html") || lower.hasSuffix(".htm")
    }

    public init(filename: String, url: String, kind: String = "", caption: String = "") {
        self.filename = filename
        self.url = url
        self.kind = kind
        self.caption = caption
    }
}

public struct ReviewGroupMember: Identifiable, Equatable, Sendable {
    public var id: String { uid }
    public let uid: String
    public let title: String
    public let type: String
    public let status: String
    public let excerpt: String
    public let outcome: String?
    public let media: [FeedMediaRef]

    public init(
        uid: String,
        title: String,
        type: String = "task",
        status: String = "active",
        excerpt: String = "",
        outcome: String? = nil,
        media: [FeedMediaRef] = []
    ) {
        self.uid = uid
        self.title = title
        self.type = type
        self.status = status
        self.excerpt = excerpt
        self.outcome = outcome
        self.media = media
    }
}

public struct UnitDetail: Equatable, Sendable {
    public let uid: String
    public let isReviewGroup: Bool
    public let title: String
    public let body: String
    public let reviewNote: String
    public let status: String
    public let type: String
    public let reviewKind: String
    public let importance: String
    public let round: Int
    public let author: String
    public let authorSessionId: String
    public let updatedAt: String
    public let tags: [String]
    public let branches: [String]
    public let media: [FeedMediaRef]
    public let attachments: [AttachmentRef]
    public let comments: [UnitComment]
    public let members: [ReviewGroupMember]
    public let decisionOptions: [String]
    public let bookmarked: Bool

    public init(
        uid: String,
        isReviewGroup: Bool = false,
        title: String,
        body: String = "",
        reviewNote: String = "",
        status: String = "review",
        type: String = "task",
        reviewKind: String = "acceptance",
        importance: String = "P2",
        round: Int = 1,
        author: String = "ARK",
        authorSessionId: String = "",
        updatedAt: String = "",
        tags: [String] = [],
        branches: [String] = [],
        media: [FeedMediaRef] = [],
        attachments: [AttachmentRef] = [],
        comments: [UnitComment] = [],
        members: [ReviewGroupMember] = [],
        decisionOptions: [String] = [],
        bookmarked: Bool = false
    ) {
        self.uid = uid
        self.isReviewGroup = isReviewGroup
        self.title = title
        self.body = body
        self.reviewNote = reviewNote
        self.status = status
        self.type = type
        self.reviewKind = reviewKind
        self.importance = importance
        self.round = max(1, round)
        self.author = author.isEmpty ? "ARK" : author
        self.authorSessionId = authorSessionId
        self.updatedAt = updatedAt
        self.tags = tags
        self.branches = branches
        self.media = media
        self.attachments = attachments
        self.comments = comments
        self.members = members
        self.decisionOptions = decisionOptions
        self.bookmarked = bookmarked
    }
}

// MARK: - Roadmap Models

public struct RoadmapDocument: Equatable, Sendable {
    public struct Lane: Identifiable, Equatable, Sendable {
        public let id: String
        public let name: String
        public let purpose: String
        public let now: String
        public let next: String
        public let colorIndex: Int
        public let stalled: Bool
        public let stalledDays: Int

        public init(
            id: String,
            name: String,
            purpose: String = "",
            now: String = "",
            next: String = "",
            colorIndex: Int = 0,
            stalled: Bool = false,
            stalledDays: Int = 0
        ) {
            self.id = id
            self.name = name
            self.purpose = purpose
            self.now = now
            self.next = next
            self.colorIndex = colorIndex
            self.stalled = stalled
            self.stalledDays = stalledDays
        }
    }

    public struct Point: Identifiable, Equatable, Sendable {
        public let id: String
        public let lane: String
        public let branch: Int
        public let date: String
        public let kind: String
        public let label: String
        public let note: String
        public let owner: Bool
        public let unitUids: [String]
        public let from: [String]
        public let linked: Set<String>
        public let branchName: String
        public let branchStatus: String
        public let stalled: Bool

        public var isMerge: Bool {
            kind == "merge" || from.count >= 2
        }

        public var displayKind: String {
            isMerge ? "merge" : kind
        }

        public init(
            id: String,
            lane: String,
            branch: Int = 0,
            date: String,
            kind: String = "milestone",
            label: String,
            note: String = "",
            owner: Bool = false,
            unitUids: [String] = [],
            from: [String] = [],
            linked: Set<String> = [],
            branchName: String = "",
            branchStatus: String = "",
            stalled: Bool = false
        ) {
            self.id = id
            self.lane = lane
            self.branch = max(0, branch)
            self.date = date
            self.kind = kind
            self.label = label
            self.note = note
            self.owner = owner
            self.unitUids = unitUids
            self.from = from
            self.linked = linked
            self.branchName = branchName
            self.branchStatus = branchStatus
            self.stalled = stalled
        }
    }

    public let revision: Int64
    public let goal: String
    public let updatedAt: String
    public let lanes: [Lane]
    public let points: [Point]

    public init(revision: Int64 = 0, goal: String = "", updatedAt: String = "", lanes: [Lane] = [], points: [Point] = []) {
        self.revision = revision
        self.goal = goal
        self.updatedAt = updatedAt
        self.lanes = lanes
        self.points = points
    }
}

/// Pure portrait Roadmap layout engine aligned 1:1 with Android `RoadmapModel.layoutPortrait`
/// + `RoadmapClarity.assignBandSlots` (T-0844 / T-0899): vertical tinted lane columns, compact
/// left date bands, per-band vertical slots, causal edges, and unfinished active/stalled tails.
public struct RoadmapPortraitLayout: Equatable, Sendable {
    public struct DateBand: Identifiable, Equatable, Sendable {
        public let id: Int
        public let startDate: String
        public let endDate: String

        public var label: String {
            let s = Self.shortDate(startDate)
            let e = Self.shortDate(endDate)
            if s.isEmpty { return e }
            if e.isEmpty || s == e { return s }
            return "\(s) – \(e)"
        }

        private static func shortDate(_ iso: String) -> String {
            let trimmed = iso.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed.count >= 10 {
                let start = trimmed.index(trimmed.startIndex, offsetBy: 5)
                let end = trimmed.index(trimmed.startIndex, offsetBy: 10)
                return String(trimmed[start..<end])
            }
            return trimmed
        }
    }

    public struct PlacedPoint: Identifiable, Equatable, Sendable {
        public var id: String { point.id }
        public let point: RoadmapDocument.Point
        public let trackIndex: Int
        public let bandIndex: Int
        public let slotIndex: Int
        public let colorIndex: Int
    }

    public struct PlacedEdge: Identifiable, Equatable, Sendable {
        public let id: String
        public let fromId: String
        public let toId: String
        public let colorIndex: Int
        public let linked: Bool
        public let isMain: Bool
    }

    public struct TailSegment: Identifiable, Equatable, Sendable {
        public var id: String { "\(laneId):\(branch):\(lastPointId)" }
        public let laneId: String
        public let lastPointId: String
        public let trackIndex: Int
        public let colorIndex: Int
        public let branch: Int
        public let isBranch: Bool
        public let stalled: Bool
        public let stalledDays: Int
        public let lastDate: String
    }

    public struct TrackColumn: Identifiable, Equatable, Sendable {
        public var id: String { "\(index):\(laneId)" }
        public let index: Int
        public let laneId: String
        public let name: String
        public let now: String
        public let next: String
        public let colorIndex: Int
        public let stalled: Bool
        public let stalledDays: Int
    }

    public let singleLaneMode: Bool
    public let columns: [TrackColumn]
    public let bands: [DateBand]
    public let points: [PlacedPoint]
    public let edges: [PlacedEdge]
    public let tails: [TailSegment]

    public var hasStalled: Bool {
        columns.contains(where: \.stalled) || tails.contains(where: \.stalled)
    }

    public var hasActiveBranchTail: Bool {
        tails.contains(where: { $0.isBranch && !$0.stalled })
    }

    public static func build(doc: RoadmapDocument, selectedLaneId: String = "") -> RoadmapPortraitLayout {
        let singleLane = !selectedLaneId.isEmpty ? doc.lanes.first(where: { $0.id == selectedLaneId }) : nil
        let visibleLanes: [RoadmapDocument.Lane] = singleLane.map { [$0] } ?? doc.lanes
        let singleMode = (singleLane != nil)
        guard !visibleLanes.isEmpty else {
            return RoadmapPortraitLayout(singleLaneMode: false, columns: [], bands: [], points: [], edges: [], tails: [])
        }

        let visibleLaneIds = Set(visibleLanes.map(\.id))
        let visibleLaneNames = Dictionary(uniqueKeysWithValues: visibleLanes.map { ($0.name, $0.id) })
        func resolveLaneId(_ raw: String) -> String {
            if visibleLaneIds.contains(raw) { return raw }
            if let mapped = visibleLaneNames[raw] { return mapped }
            return raw
        }

        let scopedPoints = doc.points
            .filter { visibleLaneIds.contains(resolveLaneId($0.lane)) }
            .sorted { lhs, rhs in
                if lhs.date != rhs.date { return lhs.date < rhs.date }
                return lhs.id < rhs.id
            }

        // Build track columns
        var columns: [TrackColumn] = []
        var laneToTrack: [String: Int] = [:]
        var branchToTrack: [Int: Int] = [:]
        if singleMode, let lane = singleLane {
            laneToTrack[lane.id] = 0
            columns.append(TrackColumn(
                index: 0,
                laneId: lane.id,
                name: lane.name,
                now: lane.now,
                next: lane.next,
                colorIndex: lane.colorIndex,
                stalled: lane.stalled,
                stalledDays: lane.stalledDays
            ))
            let branches = Array(Set(scopedPoints.filter { $0.branch > 0 }.map(\.branch))).sorted()
            for (bIdx, br) in branches.enumerated() {
                let tIdx = bIdx + 1
                branchToTrack[br] = tIdx
                let brPts = scopedPoints.filter { $0.branch == br }
                let brName = brPts.compactMap { $0.branchName.isEmpty ? nil : $0.branchName }.first ?? "Branch \(br)"
                let brStalled = brPts.contains(where: \.stalled)
                columns.append(TrackColumn(
                    index: tIdx,
                    laneId: lane.id,
                    name: brName,
                    now: "",
                    next: "",
                    colorIndex: lane.colorIndex,
                    stalled: brStalled,
                    stalledDays: brStalled ? max(1, lane.stalledDays) : 0
                ))
            }
        } else {
            for (idx, lane) in visibleLanes.enumerated() {
                laneToTrack[lane.id] = idx
                columns.append(TrackColumn(
                    index: idx,
                    laneId: lane.id,
                    name: lane.name,
                    now: lane.now,
                    next: lane.next,
                    colorIndex: lane.colorIndex,
                    stalled: lane.stalled,
                    stalledDays: lane.stalledDays
                ))
            }
        }

        // Group unique sorted dates into up to 8 chronological bands (matching Android RoadmapModel.MAX_BANDS)
        let uniqueDates = Array(Set(scopedPoints.map(\.date))).sorted()
        let maxBands = 8
        var bands: [DateBand] = []
        var dateToBand: [String: Int] = [:]
        if !uniqueDates.isEmpty {
            let groupSize = max(1, Int(ceil(Double(uniqueDates.count) / Double(maxBands))))
            var idx = 0
            while idx < uniqueDates.count {
                let endIdx = min(uniqueDates.count - 1, idx + groupSize - 1)
                let bandId = bands.count
                bands.append(DateBand(id: bandId, startDate: uniqueDates[idx], endDate: uniqueDates[endIdx]))
                for j in idx...endIdx {
                    dateToBand[uniqueDates[j]] = bandId
                }
                idx = endIdx + 1
            }
        }

        // Assign per-band vertical slots (exact port of RoadmapClarity.assignBandSlots)
        let laneColorById = Dictionary(uniqueKeysWithValues: visibleLanes.map { ($0.id, $0.colorIndex) })
        var nextFreeSlot: [String: Int] = [:]
        var slotById: [String: Int] = [:]
        var bandById: [String: Int] = [:]
        var placed: [PlacedPoint] = []
        for pt in scopedPoints {
            let lid = resolveLaneId(pt.lane)
            let track = singleMode ? (pt.branch > 0 ? (branchToTrack[pt.branch] ?? 0) : 0) : (laneToTrack[lid] ?? 0)
            let band = dateToBand[pt.date] ?? 0
            let key = "\(track):\(band)"
            var slot = nextFreeSlot[key] ?? 0
            for fid in pt.from {
                if bandById[fid] == band, let prevSlot = slotById[fid], prevSlot + 1 > slot {
                    slot = prevSlot + 1
                }
            }
            slotById[pt.id] = slot
            bandById[pt.id] = band
            nextFreeSlot[key] = slot + 1
            placed.append(PlacedPoint(
                point: pt,
                trackIndex: track,
                bandIndex: band,
                slotIndex: slot,
                colorIndex: laneColorById[lid] ?? track
            ))
        }

        let placedById = Dictionary(uniqueKeysWithValues: placed.map { ($0.point.id, $0) })

        // Build causal edges (explicit `from` edges + implicit sequential lane backbone edges)
        var edges: [PlacedEdge] = []
        var seenEdges = Set<String>()
        for pp in placed {
            for fid in pp.point.from {
                guard let prev = placedById[fid] else { continue }
                let eid = "\(fid)->\(pp.point.id)"
                guard seenEdges.insert(eid).inserted else { continue }
                let isLinked = pp.point.linked.isEmpty || pp.point.linked.contains(fid)
                let isMain = (prev.point.branch == 0 && pp.point.branch == 0 && prev.trackIndex == pp.trackIndex)
                edges.append(PlacedEdge(
                    id: eid,
                    fromId: fid,
                    toId: pp.point.id,
                    colorIndex: prev.colorIndex,
                    linked: isLinked,
                    isMain: isMain
                ))
            }
        }
        // Connect sequential points along each lane's main track (branch == 0) when no explicit `from` already connects them
        for col in columns {
            let mainPts = placed.filter { $0.trackIndex == col.index && $0.point.branch == 0 }
            guard mainPts.count >= 2 else { continue }
            for i in 1..<mainPts.count {
                let prev = mainPts[i - 1]
                let cur = mainPts[i]
                if cur.point.from.isEmpty {
                    let eid = "\(prev.point.id)->\(cur.point.id)"
                    if seenEdges.insert(eid).inserted {
                        edges.append(PlacedEdge(
                            id: eid,
                            fromId: prev.point.id,
                            toId: cur.point.id,
                            colorIndex: col.colorIndex,
                            linked: true,
                            isMain: true
                        ))
                    }
                }
            }
        }
        // Unlinked faint edges first, confirmed main edges on top
        edges.sort { lhs, rhs in
            if lhs.linked != rhs.linked { return !lhs.linked && rhs.linked }
            return !lhs.isMain && rhs.isMain
        }

        // Build unfinished tail segments down to `nowY` (active solid arrow vs red dashed stalled pause bars)
        var tails: [TailSegment] = []
        let incomingFromIds = Set(placed.flatMap { $0.point.from })
        for lane in visibleLanes {
            let lanePts = placed.filter { resolveLaneId($0.point.lane) == lane.id }
            let mainPts = lanePts.filter { $0.point.branch == 0 }
            if let lastMain = mainPts.last {
                let ended = lastMain.point.kind == "fail" || lastMain.point.branchStatus == "merged" || lastMain.point.branchStatus == "dropped"
                let mergedElsewhere = incomingFromIds.contains(lastMain.point.id) && lastMain.point.kind == "merge"
                if !ended && !mergedElsewhere {
                    tails.append(TailSegment(
                        laneId: lane.id,
                        lastPointId: lastMain.point.id,
                        trackIndex: lastMain.trackIndex,
                        colorIndex: lane.colorIndex,
                        branch: 0,
                        isBranch: false,
                        stalled: lane.stalled || lastMain.point.stalled,
                        stalledDays: lane.stalledDays,
                        lastDate: lastMain.point.date
                    ))
                }
            }
            // Active/stalled unfinished side branches
            let branchIds = Array(Set(lanePts.filter { $0.point.branch > 0 }.map(\.point.branch))).sorted()
            for br in branchIds {
                let brPts = lanePts.filter { $0.point.branch == br }
                guard let lastBr = brPts.last else { continue }
                let closed = lastBr.point.kind == "fail" || lastBr.point.branchStatus == "merged" || lastBr.point.branchStatus == "dropped" || incomingFromIds.contains(lastBr.point.id)
                if !closed {
                    tails.append(TailSegment(
                        laneId: lane.id,
                        lastPointId: lastBr.point.id,
                        trackIndex: lastBr.trackIndex,
                        colorIndex: lane.colorIndex,
                        branch: br,
                        isBranch: true,
                        stalled: lastBr.point.stalled,
                        stalledDays: lastBr.point.stalled ? max(1, lane.stalledDays) : 0,
                        lastDate: lastBr.point.date
                    ))
                }
            }
        }

        return RoadmapPortraitLayout(
            singleLaneMode: singleMode,
            columns: columns,
            bands: bands,
            points: placed,
            edges: edges,
            tails: tails
        )
    }
}

// MARK: - Sessions, Messages, Board, Queue, Bookmarks, History

public struct AgentSessionItem: Identifiable, Equatable, Sendable {
    public let id: String
    public let title: String
    public let projectId: String
    public let projectName: String
    public let status: String
    public let platform: String
    public let taskRef: String
    public let lastActivityAt: String
    public let isExternal: Bool

    public var isRunning: Bool {
        let s = status.lowercased()
        return s == "running" || s == "working" || s == "busy" || s == "active"
    }

    public init(
        id: String,
        title: String,
        projectId: String = "",
        projectName: String = "",
        status: String = "idle",
        platform: String = "",
        taskRef: String = "",
        lastActivityAt: String = "",
        isExternal: Bool = false
    ) {
        self.id = id
        self.title = title.isEmpty ? id : title
        self.projectId = projectId
        self.projectName = projectName
        self.status = status
        self.platform = platform
        self.taskRef = taskRef
        self.lastActivityAt = lastActivityAt
        self.isExternal = isExternal
    }
}

public struct SessionTranscriptItem: Identifiable, Equatable, Sendable {
    public let id: String
    public let role: String
    public let body: String
    public let at: String

    public init(id: String, role: String, body: String, at: String = "") {
        self.id = id
        self.role = role
        self.body = body
        self.at = at
    }
}

public struct MessageNoticeItem: Identifiable, Equatable, Sendable {
    public let id: String
    public let category: String
    public let uid: String
    public let projectId: String
    public let projectName: String
    public let title: String
    public let body: String
    public let author: String
    public let at: String
    public let unread: Bool

    public init(
        id: String,
        category: String,
        uid: String = "",
        projectId: String = "",
        projectName: String = "",
        title: String,
        body: String = "",
        author: String = "",
        at: String = "",
        unread: Bool = false
    ) {
        self.id = id
        self.category = category
        self.uid = uid
        self.projectId = projectId
        self.projectName = projectName
        self.title = title
        self.body = body
        self.author = author
        self.at = at
        self.unread = unread
    }
}

public struct AssistantChatMessage: Identifiable, Equatable, Sendable {
    public let id: String
    public let role: String
    public let text: String
    public let at: String

    public init(id: String, role: String, text: String, at: String = "") {
        self.id = id
        self.role = role
        self.text = text
        self.at = at
    }
}

public struct BoardDeviceItem: Identifiable, Equatable, Sendable {
    public let id: String
    public let name: String
    public let os: String
    public let online: Bool
    public let detail: String

    public init(id: String, name: String, os: String = "", online: Bool = false, detail: String = "") {
        self.id = id
        self.name = name.isEmpty ? id : name
        self.os = os
        self.online = online
        self.detail = detail
    }
}

public struct BoardGpuItem: Identifiable, Equatable, Sendable {
    public let id: String
    public let host: String
    public let name: String
    public let utilPct: Int
    public let memUsedGB: Double
    public let memTotalGB: Double
    public let ownedByMe: Bool

    public init(
        id: String,
        host: String,
        name: String,
        utilPct: Int = 0,
        memUsedGB: Double = 0,
        memTotalGB: Double = 0,
        ownedByMe: Bool = false
    ) {
        self.id = id
        self.host = host
        self.name = name
        self.utilPct = utilPct
        self.memUsedGB = memUsedGB
        self.memTotalGB = memTotalGB
        self.ownedByMe = ownedByMe
    }
}

public struct QueueJobItem: Identifiable, Equatable, Sendable {
    public let id: String
    public let title: String
    public let status: String
    public let host: String
    public let updatedAt: String

    public init(id: String, title: String, status: String, host: String = "", updatedAt: String = "") {
        self.id = id
        self.title = title
        self.status = status
        self.host = host
        self.updatedAt = updatedAt
    }
}

public struct ReviewHistoryItem: Identifiable, Equatable, Sendable {
    public let id: String
    public let uid: String
    public let title: String
    public let projectId: String
    public let projectName: String
    public let outcome: String
    public let reviewKind: String
    public let actor: String
    public let at: String

    public init(
        id: String,
        uid: String,
        title: String,
        projectId: String = "",
        projectName: String = "",
        outcome: String,
        reviewKind: String = "",
        actor: String = "",
        at: String = ""
    ) {
        self.id = id
        self.uid = uid
        self.title = title
        self.projectId = projectId
        self.projectName = projectName
        self.outcome = outcome
        self.reviewKind = reviewKind
        self.actor = actor
        self.at = at
    }
}

public struct TaskHandoffTarget: Identifiable, Equatable, Sendable {
    public enum Kind: String, Sendable {
        case existingSession
        case newDefaultSession
        case saveOnly
    }

    public let id: String
    public let kind: Kind
    public let title: String
    public let subtitle: String
    public let sessionId: String
    public let isRunning: Bool

    public init(
        id: String,
        kind: Kind,
        title: String,
        subtitle: String = "",
        sessionId: String = "",
        isRunning: Bool = false
    ) {
        self.id = id
        self.kind = kind
        self.title = title
        self.subtitle = subtitle
        self.sessionId = sessionId
        self.isRunning = isRunning
    }
}

public struct GlobalBoardSnapshot: Equatable, Sendable {
    public let projects: [ProjectInfo]
    public let feedItems: [FeedItem]
    public let sessions: [AgentSessionItem]
    public let gpus: [BoardGpuItem]
    public let devices: [BoardDeviceItem]
    public let pulseWindows: [String: TokenCurveScale.WindowSeries]
    public let unreadReplyCount: Int
    public let unreadMentionCount: Int
    public let unreadWaitingCount: Int

    public var runningAgentCount: Int {
        sessions.filter(\.isRunning).count
    }

    public var onlineDeviceCount: Int {
        devices.filter(\.online).count
    }

    public init(
        projects: [ProjectInfo] = [],
        feedItems: [FeedItem] = [],
        sessions: [AgentSessionItem] = [],
        gpus: [BoardGpuItem] = [],
        devices: [BoardDeviceItem] = [],
        pulseWindows: [String: TokenCurveScale.WindowSeries] = [:],
        unreadReplyCount: Int = 0,
        unreadMentionCount: Int = 0,
        unreadWaitingCount: Int = 0
    ) {
        self.projects = projects
        self.feedItems = feedItems
        self.sessions = sessions
        self.gpus = gpus
        self.devices = devices
        self.pulseWindows = pulseWindows
        self.unreadReplyCount = unreadReplyCount
        self.unreadMentionCount = unreadMentionCount
        self.unreadWaitingCount = unreadWaitingCount
    }
}

// MARK: - JSON Parsers (1:1 tolerant decoding matching ARK Go server & Android SimpleFeedModel)

public enum WorkspaceParsers {
    public static func parseBoard(from root: [String: Any]) -> GlobalBoardSnapshot {
        var projects: [ProjectInfo] = []
        var feedItems: [FeedItem] = []
        var sessions: [AgentSessionItem] = []
        var seenSessions = Set<String>()

        let rawProjects = (root["projects"] as? [[String: Any]]) ?? []
        for proj in rawProjects {
            let pid = str(proj["id"])
            let pname = str(proj["name"], fallback: pid)
            let archived = (proj["archived"] as? Bool) ?? false
            if archived { continue }

            let needs = (proj["needs_you"] as? [String: Any]) ?? [:]
            var projItems: [FeedItem] = []
            projItems.append(contentsOf: parseReviewGroups(needs["review_groups"] ?? needs["groups"], projectId: pid, projectName: pname))
            projItems.append(contentsOf: parseNeedsUnits(needs["reviews"] ?? needs["items"], defaultKind: "acceptance", projectId: pid, projectName: pname))
            projItems.append(contentsOf: parseNeedsUnits(needs["approvals"], defaultKind: "approval", projectId: pid, projectName: pname))
            projItems.append(contentsOf: parseNeedsUnits(needs["decisions"], defaultKind: "decision", projectId: pid, projectName: pname))
            projItems.append(contentsOf: parseNeedsUnits(needs["questions"], defaultKind: "question", projectId: pid, projectName: pname))
            projItems.append(contentsOf: parseNeedsUnits(needs["assigned"], defaultKind: "assigned", projectId: pid, projectName: pname))

            let dedupedProjItems = deduplicateFeed(projItems)
            feedItems.append(contentsOf: dedupedProjItems)

            let projSessions = parseSessions(proj["agents"] ?? proj["sessions"], projectId: pid, projectName: pname, isExternal: false)
            for s in projSessions where seenSessions.insert(s.id).inserted {
                sessions.append(s)
            }

            let unreadCount = dedupedProjItems.filter(\.unread).count
            let running = projSessions.filter(\.isRunning).count
            projects.append(ProjectInfo(
                id: pid,
                name: pname,
                itemCount: dedupedProjItems.count,
                unreadCount: unreadCount,
                runningAgents: running,
                archived: archived
            ))
        }

        // Top-level agents/sessions if present
        for s in parseSessions(root["agents"] ?? root["sessions"], projectId: "", projectName: "", isExternal: false)
        where seenSessions.insert(s.id).inserted {
            sessions.append(s)
        }

        // Top-level GPUs & devices (with fallback to nested runtime_pulse GPU servers matching real Go /api/me/board)
        var gpus = parseGpus(root["gpus"] ?? (root["gpu"] as? [String: Any])?["gpus"])
        if gpus.isEmpty {
            gpus = parsePulseServerGpus(from: root["pulse"])
        }
        if gpus.isEmpty {
            var seenGpus = Set<String>()
            for proj in rawProjects {
                for gpu in parsePulseServerGpus(from: proj["pulse"]) {
                    let key = "\(gpu.host)::\(gpu.id)"
                    if seenGpus.insert(key).inserted {
                        gpus.append(gpu)
                    }
                }
            }
        }
        let devices = parseDevices(root["devices"])
        var pulseWindows = TokenCurveScale.parseWindows(fromPulse: root["pulse"] as? [String: Any])
        if pulseWindows.isEmpty {
            for proj in rawProjects {
                let pw = TokenCurveScale.parseWindows(fromPulse: proj["pulse"] as? [String: Any])
                if !pw.isEmpty {
                    pulseWindows = pw
                    break
                }
            }
        }

        // Sort feed items: unread first, then priority (P0 > P1 > P2), then newest updatedAt
        feedItems = deduplicateFeed(feedItems).sorted { lhs, rhs in
            if lhs.unread != rhs.unread { return lhs.unread && !rhs.unread }
            let lp = importanceRank(lhs.importance)
            let rp = importanceRank(rhs.importance)
            if lp != rp { return lp < rp }
            return lhs.updatedAt > rhs.updatedAt
        }

        let counts = (root["unread_counts"] as? [String: Any]) ?? (root["counts"] as? [String: Any]) ?? [:]
        return GlobalBoardSnapshot(
            projects: projects,
            feedItems: feedItems,
            sessions: sessions,
            gpus: gpus,
            devices: devices,
            pulseWindows: pulseWindows,
            unreadReplyCount: intVal(counts["replies"] ?? counts["reply"]),
            unreadMentionCount: intVal(counts["mentions"] ?? counts["mention"]),
            unreadWaitingCount: intVal(counts["waiting"])
        )
    }

    public static func parseReviewGroups(_ raw: Any?, projectId: String, projectName: String) -> [FeedItem] {
        guard let list = raw as? [[String: Any]] else { return [] }
        var out: [FeedItem] = []
        for g in list {
            let gid = str(g["id"], fallback: str(g["uid"]))
            guard !gid.isEmpty else { continue }
            let rk = AutoApprovalGuard.normalizeReviewStage(str(g["review_kind"], fallback: "acceptance"))
            let kind = rk == "approval" ? "approval" : "acceptance"
            let title = str(g["title"], fallback: gid)
            let note = str(g["review_note"], fallback: str(g["summary"]))
            let unread = (g["unread"] as? Bool) ?? (g["new"] as? Bool) ?? false

            // Aggregate media from group + members (T-1043 parity!)
            var media = parseMedia(g["media"])
            var branches = parseBranches(g["tags"] ?? g["branches"])
            if let members = g["members"] as? [[String: Any]] {
                for m in members {
                    media.append(contentsOf: parseMedia(m["media"]))
                    branches.append(contentsOf: parseBranches(m["tags"] ?? m["branches"]))
                }
            }
            media = deduplicateMedia(media)
            branches = Array(NSOrderedSet(array: branches).compactMap { $0 as? String })

            let authorRaw = str(g["opened_by"], fallback: str(g["created_by"], fallback: "ARK"))
            out.append(FeedItem(
                uid: gid,
                targetKind: .reviewGroup,
                reviewGroupId: gid,
                projectId: projectId,
                projectName: projectName,
                title: title,
                reviewNote: note,
                bodyText: str(g["summary"]),
                excerpt: cleanExcerpt(note.isEmpty ? str(g["summary"]) : note),
                kind: kind,
                reviewKind: rk,
                unitType: "review_group",
                status: str(g["status"], fallback: "review"),
                unread: unread,
                media: media,
                authorLabel: displayAuthor(authorRaw),
                authorSessionId: str(g["session_id"]),
                authorIsAgent: authorRaw.lowercased().hasPrefix("agent:") || authorRaw.isEmpty,
                updatedAt: str(g["updated_at"], fallback: str(g["opened_at"])),
                commentCount: intVal(g["comments_open"] ?? g["comment_count"]),
                round: max(1, intVal(g["round"], fallback: 1)),
                importance: normalizeImportance(str(g["importance"], fallback: "P2")),
                branches: branches,
                pendingCount: intVal(g["pending"]),
                seenKey: str(g["key"], fallback: "rg:\(gid)")
            ))
        }
        return out
    }

    public static func parseNeedsUnits(_ raw: Any?, defaultKind: String, projectId: String, projectName: String) -> [FeedItem] {
        guard let list = raw as? [[String: Any]] else { return [] }
        var out: [FeedItem] = []
        for item in list {
            let uid = str(item["uid"], fallback: str(item["id"]))
            guard !uid.isEmpty else { continue }
            let unitType = str(item["type"], fallback: defaultKind == "decision" ? "decision" : "task")
            let rawRK = str(item["review_kind"])
            let kind: String
            if unitType == "decision" || defaultKind == "decision" {
                kind = "decision"
            } else if AutoApprovalGuard.normalizeReviewStage(rawRK) == "approval" || defaultKind == "approval" {
                kind = "approval"
            } else if defaultKind == "question" || unitType == "question" {
                kind = "question"
            } else if defaultKind == "assigned" {
                kind = "assigned"
            } else {
                kind = "acceptance"
            }
            let title = str(item["title"], fallback: uid)
            let reviewNote = str(item["review_note"])
            let body = str(item["body"], fallback: str(item["excerpt_plain"], fallback: str(item["excerpt"])))
            let excerptSource = reviewNote.isEmpty ? body : reviewNote
            let authorRaw = str(item["author"], fallback: str(item["created_by"], fallback: str(item["owner"], fallback: "ARK")))
            let unread = (item["unread"] as? Bool) ?? (item["new"] as? Bool) ?? false

            out.append(FeedItem(
                uid: uid,
                targetKind: .unit,
                unitUid: uid,
                projectId: str(item["project_id"], fallback: projectId),
                projectName: str(item["project_name"], fallback: projectName),
                title: title,
                reviewNote: reviewNote,
                bodyText: body,
                excerpt: cleanExcerpt(excerptSource),
                kind: kind,
                reviewKind: rawRK.isEmpty ? (kind == "approval" ? "approval" : (kind == "decision" ? "decision" : "acceptance")) : rawRK,
                unitType: unitType,
                status: str(item["status"], fallback: "review"),
                unread: unread,
                media: parseMedia(item["media"]),
                authorLabel: displayAuthor(authorRaw),
                authorSessionId: str(item["owner_session"], fallback: str(item["session_id"])),
                authorIsAgent: authorRaw.lowercased().hasPrefix("agent:") || authorRaw.isEmpty,
                updatedAt: str(item["updated_at"], fallback: str(item["created_at"])),
                commentCount: intVal(item["comment_count"] ?? item["comments_open"]),
                round: max(1, intVal(item["review_round"] ?? item["round"], fallback: 1)),
                importance: normalizeImportance(str(item["importance"], fallback: "P2")),
                branches: parseBranches(item["tags"] ?? item["branches"]),
                blocked: (item["blocked"] as? Bool) ?? (item["is_blocked"] as? Bool) ?? false,
                overdue: (item["overdue"] as? Bool) ?? (item["is_overdue"] as? Bool) ?? false,
                bookmarked: (item["bookmarked"] as? Bool) ?? false,
                decisionOptions: parseDecisionOptions(fromBody: body, explicit: item["options"]),
                seenKey: str(item["key"], fallback: uid)
            ))
        }
        return out
    }

    public static func parseUnitDetail(from root: [String: Any], fallbackUid: String) -> UnitDetail {
        let u = (root["unit"] as? [String: Any]) ?? root
        let uid = str(u["uid"], fallback: fallbackUid)
        let body = str(u["body"])
        let reviewNote = str(u["review_note"], fallback: str((root["review"] as? [String: Any])?["note"]))
        let tags = (u["tags"] as? [String]) ?? []
        let comments = parseComments(root["comments"] ?? u["comments"])
        let media = parseMedia(root["media"] ?? u["media"])
        let attachments = parseAttachments(root["assets"] ?? root["attachments"] ?? u["assets"])
        let authorRaw = str(u["created_by"], fallback: str(u["author"], fallback: "ARK"))
        return UnitDetail(
            uid: uid,
            isReviewGroup: false,
            title: str(u["title"], fallback: uid),
            body: body,
            reviewNote: reviewNote,
            status: str(u["status"], fallback: "review"),
            type: str(u["type"], fallback: "task"),
            reviewKind: str(u["review_kind"], fallback: str((root["review"] as? [String: Any])?["review_kind"], fallback: "acceptance")),
            importance: normalizeImportance(str(u["importance"], fallback: "P2")),
            round: max(1, intVal((root["review"] as? [String: Any])?["round"] ?? u["review_round"], fallback: 1)),
            author: displayAuthor(authorRaw),
            authorSessionId: str(u["owner_session"]),
            updatedAt: str(u["updated_at"], fallback: str(u["created_at"])),
            tags: tags,
            branches: parseBranches(tags),
            media: media,
            attachments: attachments,
            comments: comments,
            members: [],
            decisionOptions: parseDecisionOptions(fromBody: body, explicit: u["options"]),
            bookmarked: (u["bookmarked"] as? Bool) ?? false
        )
    }

    public static func parseReviewGroupDetail(from root: [String: Any], fallbackId: String) -> UnitDetail {
        let g = (root["review"] as? [String: Any]) ?? (root["group"] as? [String: Any]) ?? root
        let gid = str(g["id"], fallback: fallbackId)
        var members: [ReviewGroupMember] = []
        var allMedia = parseMedia(g["media"])
        var allBranches: [String] = []
        if let rawMembers = g["members"] as? [[String: Any]] {
            for m in rawMembers {
                let mMedia = parseMedia(m["media"])
                allMedia.append(contentsOf: mMedia)
                allBranches.append(contentsOf: parseBranches(m["tags"] ?? m["branches"]))
                members.append(ReviewGroupMember(
                    uid: str(m["uid"]),
                    title: str(m["title"], fallback: str(m["uid"])),
                    type: str(m["type"], fallback: "task"),
                    status: str(m["status"], fallback: "active"),
                    excerpt: cleanExcerpt(str(m["excerpt_plain"], fallback: str(m["excerpt"]))),
                    outcome: m["outcome"] as? String,
                    media: mMedia
                ))
            }
        }
        let authorRaw = str(g["opened_by"], fallback: str(g["created_by"], fallback: "ARK"))
        return UnitDetail(
            uid: gid,
            isReviewGroup: true,
            title: str(g["title"], fallback: gid),
            body: str(g["summary"]),
            reviewNote: str(g["review_note"]),
            status: str(g["status"], fallback: "review"),
            type: "review_group",
            reviewKind: str(g["review_kind"], fallback: "acceptance"),
            importance: "P2",
            round: max(1, intVal(g["round"], fallback: 1)),
            author: displayAuthor(authorRaw),
            authorSessionId: "",
            updatedAt: str(g["updated_at"], fallback: str(g["opened_at"])),
            tags: [],
            branches: Array(NSOrderedSet(array: allBranches).compactMap { $0 as? String }),
            media: deduplicateMedia(allMedia),
            attachments: [],
            comments: parseComments(g["comments"] ?? root["comments"]),
            members: members,
            decisionOptions: [],
            bookmarked: false
        )
    }

    public static func parseRoadmap(from root: [String: Any]) -> RoadmapDocument {
        let rm = (root["roadmap"] as? [String: Any]) ?? root
        let rev = (rm["revision"] as? NSNumber)?.int64Value ?? (root["revision"] as? NSNumber)?.int64Value ?? (root["project_revision"] as? NSNumber)?.int64Value ?? 0
        let goal = str(rm["goal"], fallback: str(root["goal"]))
        let updatedAt = str(rm["updated_at"], fallback: str(root["updated_at"]))
        var lanes: [RoadmapDocument.Lane] = []
        var points: [RoadmapDocument.Point] = []
        var seenPointIds = Set<String>()

        func parsePoint(_ p: [String: Any], idx: Int, defaultLane: String) -> RoadmapDocument.Point {
            var uids: [String] = []
            if let rawUnits = (p["units"] ?? p["unit_uids"]) as? [Any] {
                for u in rawUnits {
                    if let s = u as? String { uids.append(s) }
                    else if let d = u as? [String: Any], !str(d["uid"]).isEmpty { uids.append(str(d["uid"])) }
                }
            }
            let fromIds: [String] = (p["from"] as? [Any])?.compactMap { ($0 as? String)?.trimmingCharacters(in: .whitespacesAndNewlines) }.filter { !$0.isEmpty } ?? []
            let linkedIds: Set<String> = Set((p["linked"] as? [Any])?.compactMap { ($0 as? String)?.trimmingCharacters(in: .whitespacesAndNewlines) }.filter { !$0.isEmpty } ?? [])
            return RoadmapDocument.Point(
                id: str(p["id"], fallback: "pt_\(idx)"),
                lane: str(p["lane"], fallback: defaultLane),
                branch: intVal(p["branch"]),
                date: str(p["date"]),
                kind: str(p["kind"], fallback: "ok"),
                label: str(p["label"], fallback: str(p["title"])),
                note: str(p["note"]),
                owner: (p["owner"] as? Bool) ?? false,
                unitUids: uids,
                from: fromIds,
                linked: linkedIds,
                branchName: str(p["branch_name"]),
                branchStatus: str(p["branch_status"]),
                stalled: (p["branch_stalled"] as? Bool) ?? (p["stalled"] as? Bool) ?? false
            )
        }

        if let rawLanes = rm["lanes"] as? [[String: Any]] {
            for (idx, l) in rawLanes.enumerated() {
                let laneId = str(l["id"], fallback: "lane_\(idx)")
                let laneName = str(l["name"], fallback: str(l["title"], fallback: laneId))
                let stalledDays = intVal(l["stalled_days"] ?? l["stalledDays"])
                let stalled = (l["stalled"] as? Bool) ?? (stalledDays > 0)
                lanes.append(RoadmapDocument.Lane(
                    id: laneId,
                    name: laneName,
                    purpose: str(l["purpose"], fallback: str(l["question"])),
                    now: str(l["now"]),
                    next: str(l["next"]),
                    colorIndex: idx,
                    stalled: stalled,
                    stalledDays: stalledDays
                ))
                // Support nested lane.points in addition to canonical top-level rm["points"]
                if let nestedPoints = l["points"] as? [[String: Any]] {
                    for (pIdx, p) in nestedPoints.enumerated() {
                        let parsed = parsePoint(p, idx: points.count + pIdx, defaultLane: laneId)
                        let ptWithLane = RoadmapDocument.Point(
                            id: parsed.id,
                            lane: laneId,
                            branch: parsed.branch,
                            date: parsed.date,
                            kind: parsed.kind,
                            label: parsed.label,
                            note: parsed.note,
                            owner: parsed.owner,
                            unitUids: parsed.unitUids,
                            from: parsed.from,
                            linked: parsed.linked,
                            branchName: parsed.branchName,
                            branchStatus: parsed.branchStatus,
                            stalled: parsed.stalled
                        )
                        if seenPointIds.insert(ptWithLane.id).inserted {
                            points.append(ptWithLane)
                        }
                    }
                }
            }
        }
        if let rawPoints = rm["points"] as? [[String: Any]] {
            for (idx, p) in rawPoints.enumerated() {
                let parsed = parsePoint(p, idx: idx, defaultLane: "")
                if seenPointIds.insert(parsed.id).inserted {
                    points.append(parsed)
                }
            }
        }
        return RoadmapDocument(revision: rev, goal: goal, updatedAt: updatedAt, lanes: lanes, points: points)
    }

    public static func parseSessions(_ raw: Any?, projectId: String, projectName: String, isExternal: Bool) -> [AgentSessionItem] {
        guard let list = raw as? [[String: Any]] else { return [] }
        return list.compactMap { s in
            let id = str(s["id"], fallback: str(s["session_id"], fallback: str(s["target"])))
            guard !id.isEmpty else { return nil }
            return AgentSessionItem(
                id: id,
                title: str(s["title"], fallback: str(s["name"], fallback: id)),
                projectId: str(s["project_id"], fallback: str(s["_project_id"], fallback: projectId)),
                projectName: str(s["project_name"], fallback: str(s["_project_name"], fallback: projectName)),
                status: str(s["status"], fallback: str(s["state"], fallback: ((s["busy"] as? Bool) == true ? "running" : "idle"))),
                platform: str(s["platform_label"], fallback: str(s["platform"])),
                taskRef: str(s["task_ref"], fallback: str(s["unit"])),
                lastActivityAt: str(s["last_activity_at"], fallback: str(s["last_at"], fallback: str(s["updated_at"]))),
                isExternal: isExternal || ((s["external"] as? Bool) ?? false)
            )
        }
    }

    public static func parseGpus(_ raw: Any?, defaultHost: String = "local") -> [BoardGpuItem] {
        guard let list = raw as? [[String: Any]] else { return [] }
        return list.enumerated().map { idx, g in
            let memUsedGB: Double = {
                if let gb = (g["mem_used_gb"] as? NSNumber)?.doubleValue { return gb }
                if let mb = (g["mem_used_mb"] as? NSNumber)?.doubleValue { return mb / 1024.0 }
                if let mb = (g["memory_used_mb"] as? NSNumber)?.doubleValue { return mb / 1024.0 }
                return 0
            }()
            let memTotalGB: Double = {
                if let gb = (g["mem_total_gb"] as? NSNumber)?.doubleValue { return gb }
                if let mb = (g["mem_total_mb"] as? NSNumber)?.doubleValue { return mb / 1024.0 }
                if let mb = (g["memory_total_mb"] as? NSNumber)?.doubleValue { return mb / 1024.0 }
                return 0
            }()
            let owned = (g["owned_by_me"] as? Bool) ?? (g["ours"] as? Bool) ?? (str(g["state"]) == "ours")
            let rawIdx = (g["index"] as? NSNumber)?.intValue ?? idx
            return BoardGpuItem(
                id: str(g["id"], fallback: "gpu_\(rawIdx)"),
                host: str(g["host"], fallback: str(g["server"], fallback: defaultHost)),
                name: str(g["name"], fallback: "GPU \(rawIdx)"),
                utilPct: intVal(g["util_pct"] ?? g["utilization_pct"] ?? g["util"] ?? g["utilization"]),
                memUsedGB: memUsedGB,
                memTotalGB: memTotalGB,
                ownedByMe: owned
            )
        }
    }

    public static func parsePulseServerGpus(from pulseRaw: Any?) -> [BoardGpuItem] {
        guard let pulse = pulseRaw as? [String: Any],
              let gpuObj = pulse["gpu"] as? [String: Any],
              let servers = gpuObj["servers"] as? [[String: Any]] else { return [] }
        var out: [BoardGpuItem] = []
        for srv in servers {
            let host = str(srv["name"], fallback: str(srv["id"], fallback: "local"))
            out.append(contentsOf: parseGpus(srv["gpus"] ?? srv["slots"], defaultHost: host))
        }
        return out
    }

    public static func parseDevices(_ raw: Any?) -> [BoardDeviceItem] {
        guard let list = raw as? [[String: Any]] else { return [] }
        return list.enumerated().map { idx, d in
            let online = (d["online"] as? Bool) ?? (str(d["status"]).lowercased() == "online")
            return BoardDeviceItem(
                id: str(d["id"], fallback: "dev_\(idx)"),
                name: str(d["name"], fallback: str(d["hostname"], fallback: str(d["id"]))),
                os: str(d["os"], fallback: str(d["platform"])),
                online: online,
                detail: str(d["arch"], fallback: str(d["status"]))
            )
        }
    }

    public static func parseComments(_ raw: Any?) -> [UnitComment] {
        guard let list = raw as? [[String: Any]] else { return [] }
        return list.compactMap { c in
            let id = intVal(c["id"])
            let body = str(c["body"])
            guard !body.isEmpty else { return nil }
            return UnitComment(
                id: id,
                author: displayAuthor(str(c["author"], fallback: str(c["author_label"], fallback: "User"))),
                authorKind: str(c["author_kind"], fallback: "user"),
                kind: str(c["kind"], fallback: "comment"),
                body: body,
                createdAt: str(c["created_at"]),
                replyTo: (c["reply_to"] as? NSNumber)?.intValue,
                resolved: (c["resolved"] as? Bool) ?? false
            )
        }
    }

    public static func parseMedia(_ raw: Any?) -> [FeedMediaRef] {
        guard let list = raw as? [[String: Any]] else { return [] }
        return list.compactMap { m in
            let url = str(m["raw_url"], fallback: str(m["url"]))
            guard !url.isEmpty else { return nil }
            let thumb = str(m["thumb_url"], fallback: url)
            let kind = str(m["kind"]).lowercased()
            let isVideo = kind == "video" || url.lowercased().hasSuffix(".mp4") || url.lowercased().hasSuffix(".mov")
            return FeedMediaRef(
                url: url,
                thumbUrl: thumb,
                caption: str(m["caption"]),
                isVideo: isVideo,
                mediaId: (m["id"] as? NSNumber)?.int64Value ?? 0,
                isNew: (m["new"] as? Bool) ?? false
            )
        }
    }

    public static func parseAttachments(_ raw: Any?) -> [AttachmentRef] {
        guard let list = raw as? [[String: Any]] else { return [] }
        return list.compactMap { a in
            let url = str(a["raw_url"], fallback: str(a["url"]))
            let name = str(a["filename"], fallback: str(a["name"], fallback: url))
            guard !url.isEmpty else { return nil }
            return AttachmentRef(filename: name, url: url, kind: str(a["kind"]), caption: str(a["caption"]))
        }
    }

    public static func parseBranches(_ raw: Any?) -> [String] {
        guard let arr = raw as? [Any] else { return [] }
        var out: [String] = []
        for item in arr {
            let s = (item as? String) ?? ""
            if s.hasPrefix("branch:") {
                let name = String(s.dropFirst("branch:".count)).trimmingCharacters(in: .whitespacesAndNewlines)
                if !name.isEmpty && !out.contains(name) { out.append(name) }
            }
        }
        return out
    }

    public static func parseDecisionOptions(fromBody body: String, explicit: Any?) -> [String] {
        if let arr = explicit as? [String], !arr.isEmpty { return arr }
        var out: [String] = []
        var inOptions = false
        for rawLine in body.components(separatedBy: .newlines) {
            let line = rawLine.trimmingCharacters(in: .whitespaces)
            if line.hasPrefix("## ") {
                let h = line.dropFirst(3).lowercased()
                inOptions = h.contains("option") || h.contains("选项")
                continue
            }
            if inOptions {
                if line.hasPrefix("- ") || line.hasPrefix("* ") {
                    let opt = String(line.dropFirst(2)).trimmingCharacters(in: .whitespaces)
                    if !opt.isEmpty { out.append(opt) }
                } else if let dotRange = line.range(of: #"^\d+[\.\)]\s+"#, options: .regularExpression) {
                    let opt = String(line[dotRange.upperBound...]).trimmingCharacters(in: .whitespaces)
                    if !opt.isEmpty { out.append(opt) }
                }
            }
        }
        return out
    }

    public static func cleanExcerpt(_ raw: String, limit: Int = 180) -> String {
        let collapsed = raw
            .replacingOccurrences(of: #"\!\[[^\]]*\]\([^\)]*\)"#, with: "", options: .regularExpression)
            .replacingOccurrences(of: #"\[([^\]]+)\]\([^\)]*\)"#, with: "$1", options: .regularExpression)
            .replacingOccurrences(of: #"[#*_`>]+"#, with: "", options: .regularExpression)
            .replacingOccurrences(of: #"\s+"#, with: " ", options: .regularExpression)
            .trimmingCharacters(in: .whitespacesAndNewlines)
        guard collapsed.count > limit else { return collapsed }
        return String(collapsed.prefix(limit)) + "…"
    }

    public static func displayAuthor(_ raw: String) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty { return "ARK" }
        if trimmed.lowercased().hasPrefix("agent:") { return "ARK" }
        if trimmed.lowercased().hasPrefix("human:") {
            let rest = String(trimmed.dropFirst(6))
            return rest.isEmpty ? "User" : rest
        }
        return trimmed
    }

    public static func normalizeImportance(_ raw: String) -> String {
        switch raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "p0", "critical": return "P0"
        case "p1", "high": return "P1"
        case "p3", "low": return "P3"
        default: return "P2"
        }
    }

    private static func importanceRank(_ imp: String) -> Int {
        switch imp.uppercased() {
        case "P0": return 0
        case "P1": return 1
        case "P2": return 2
        default: return 3
        }
    }

    private static func deduplicateFeed(_ items: [FeedItem]) -> [FeedItem] {
        var seen = Set<String>()
        var out: [FeedItem] = []
        for item in items where seen.insert(item.id).inserted {
            out.append(item)
        }
        return out
    }

    private static func deduplicateMedia(_ items: [FeedMediaRef]) -> [FeedMediaRef] {
        var seen = Set<String>()
        var out: [FeedMediaRef] = []
        for m in items where seen.insert(m.url).inserted {
            out.append(m)
        }
        return out
    }

    public static func str(_ val: Any?, fallback: String = "") -> String {
        if let s = val as? String {
            let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
            return t.isEmpty ? fallback : t
        }
        if let n = val as? NSNumber { return n.stringValue }
        return fallback
    }

    public static func intVal(_ val: Any?, fallback: Int = 0) -> Int {
        if let n = val as? NSNumber { return n.intValue }
        if let s = val as? String, let i = Int(s) { return i }
        return fallback
    }
}
