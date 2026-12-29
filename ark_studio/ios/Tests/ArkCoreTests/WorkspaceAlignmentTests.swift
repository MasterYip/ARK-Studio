// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import XCTest
@testable import ArkCore

private final class WorkspaceStubBox: @unchecked Sendable {
    private let lock = NSLock()
    private var handler: (@Sendable (URLRequest) throws -> (HTTPURLResponse, Data))?
    func set(_ value: (@Sendable (URLRequest) throws -> (HTTPURLResponse, Data))?) {
        lock.lock()
        handler = value
        lock.unlock()
    }
    func get() -> (@Sendable (URLRequest) throws -> (HTTPURLResponse, Data))? {
        lock.lock()
        defer { lock.unlock() }
        return handler
    }
}

private final class WorkspaceStubURLProtocol: URLProtocol {
    static let box = WorkspaceStubBox()
    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func startLoading() {
        guard let handler = Self.box.get() else {
            client?.urlProtocol(self, didFailWithError: URLError(.badServerResponse))
            return
        }
        do {
            let (resp, data) = try handler(request)
            client?.urlProtocol(self, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: data)
            client?.urlProtocolDidFinishLoading(self)
        } catch {
            client?.urlProtocol(self, didFailWithError: error)
        }
    }
    override func stopLoading() {}
}

private final class RequestLog: @unchecked Sendable {
    private let lock = NSLock()
    private var entries: [(String, String, String)] = []
    func append(_ method: String, _ path: String, _ body: String) {
        lock.lock()
        entries.append((method, path, body))
        lock.unlock()
    }
    func snapshot() -> [(String, String, String)] {
        lock.lock()
        defer { lock.unlock() }
        return entries
    }
}

final class WorkspaceAlignmentTests: XCTestCase {
    private func makeClient() -> ArkApiClient {
        let cfg = URLSessionConfiguration.ephemeral
        cfg.protocolClasses = [WorkspaceStubURLProtocol.self]
        let session = URLSession(configuration: cfg)
        return ArkApiClient(
            baseUrl: "https://ark.example.com",
            token: "arkm_test_token_123456",
            deviceId: "dev_ios_test",
            session: session
        ).forProject("prj_demo")
    }

    override func tearDown() {
        WorkspaceStubURLProtocol.box.set(nil)
        super.tearDown()
    }

    // MARK: - 1. ArkThemeTokens & WCAG Contrast Parity

    func testSemanticRolesMeetWCAGAAOnSurfaceAndTint() {
        for role in ArkThemeTokens.SemanticRole.allCases {
            let light = ArkThemeTokens.role(role, dark: false)
            XCTAssertGreaterThanOrEqual(
                ArkThemeTokens.contrastRatio(light.base, ArkThemeTokens.lightSurface),
                ArkThemeTokens.wcagAA,
                "Light role \(role.rawValue) base must meet WCAG AA on light surface"
            )
            XCTAssertGreaterThanOrEqual(
                ArkThemeTokens.contrastRatio(light.base, light.bg),
                ArkThemeTokens.wcagAA,
                "Light role \(role.rawValue) base must meet WCAG AA on role tint bg"
            )
            XCTAssertGreaterThanOrEqual(
                ArkThemeTokens.contrastRatio(light.on, light.solid),
                ArkThemeTokens.wcagAA,
                "Light role \(role.rawValue) solid pill must meet WCAG AA"
            )

            let dark = ArkThemeTokens.role(role, dark: true)
            XCTAssertGreaterThanOrEqual(
                ArkThemeTokens.contrastRatio(dark.base, ArkThemeTokens.darkSurface),
                ArkThemeTokens.wcagAA,
                "Dark role \(role.rawValue) base must meet WCAG AA on dark surface"
            )
            XCTAssertGreaterThanOrEqual(
                ArkThemeTokens.contrastRatio(dark.base, dark.bg),
                ArkThemeTokens.wcagAA,
                "Dark role \(role.rawValue) base must meet WCAG AA on dark role tint bg"
            )
            XCTAssertGreaterThanOrEqual(
                ArkThemeTokens.contrastRatio(dark.on, dark.solid),
                ArkThemeTokens.wcagAA,
                "Dark role \(role.rawValue) solid pill must meet WCAG AA"
            )
        }
        XCTAssertEqual(ArkThemeTokens.lightSurfaces.brandBlue, 0xFF2563EB)
        XCTAssertEqual(ArkThemeTokens.lightSurfaces.canvas, 0xFFF6F7F9)
        XCTAssertEqual(ArkThemeTokens.darkSurfaces.canvas, 0xFF0F141C)
        XCTAssertEqual(ArkThemeTokens.parseHex("#2563EB"), 0xFF2563EB)
        XCTAssertNil(ArkThemeTokens.parseHex("2563EB"))
        XCTAssertEqual(ArkThemeTokens.initials(for: "agent:MasterYip"), "MA")
        XCTAssertEqual(ArkThemeTokens.avatarColor(for: "ARK"), 0xFFB45309)
        let lifted = ArkThemeTokens.ensureContrast(0xFF999999, against: 0xFFFFFFFF, minRatio: 4.5, lighten: false)
        XCTAssertGreaterThanOrEqual(ArkThemeTokens.contrastRatio(lifted, 0xFFFFFFFF), 4.5)
    }

    // MARK: - 2. AutoApprovalGuard Cross-Stage Isolation (T-1060 Regression)

    func testAutoApprovalCrossStageIsolationPreventsRedlineBleed() {
        let cfg = AutoApprovalGuard.Config.parse(from: [
            "config": [
                "enabled": true,
                "mode": "auto",
                "allowed_kinds": [
                    "plan_approval": true,
                    "delivery_acceptance": false,
                    "decision_recommended": true,
                ],
            ]
        ])
        XCTAssertTrue(cfg.isKindAllowed("approval"))
        XCTAssertFalse(cfg.isKindAllowed("acceptance"))
        XCTAssertTrue(cfg.isKindAllowed("decision"))

        let stage1Redline = AutoApprovalGuard.Record.parse(from: [
            "id": "aa_1060",
            "target_ref": "T-1060",
            "review_kind": "plan_approval",
            "status": "blocked_redline",
            "confidence": 0.92,
            "redline_hits": [["label_zh": "触及主干合入红线"]],
        ])
        XCTAssertNotNil(stage1Redline)
        XCTAssertEqual(stage1Redline?.reviewKind, "approval")
        XCTAssertTrue(stage1Redline?.isRedlineBlocked == true)

        // Stage-1 approval card sees its Stage-1 redline banner
        XCTAssertTrue(AutoApprovalGuard.isRecordVisible(stage1Redline, config: cfg, liveStage: "approval"))
        // Stage-2 acceptance card MUST NEVER show Stage-1 approval redline when delivery_acceptance is false
        XCTAssertFalse(AutoApprovalGuard.isRecordVisible(stage1Redline, config: cfg, liveStage: "acceptance"))

        // Even if delivery_acceptance were enabled, a Stage-1 record MUST NOT bleed into Stage-2 acceptance
        let allEnabled = AutoApprovalGuard.Config(enabled: true, planApproval: true, deliveryAcceptance: true, decisionRecommended: true)
        XCTAssertFalse(AutoApprovalGuard.isRecordVisible(stage1Redline, config: allEnabled, liveStage: "acceptance"))

        // Audit history passes liveStage="" and retains full visibility
        XCTAssertTrue(AutoApprovalGuard.isRecordVisible(stage1Redline, config: cfg, liveStage: ""))
    }

    // MARK: - 3. TokenCurveScale 6-Parameter Contract, EMA & Y-Scale (T-1059 / T-1072)

    func testTokenCurvePrefsRoundTripSmoothingAndScaling() {
        let mePayload: [String: Any] = [
            "profile": [
                "prefs": [
                    "token_curve": [
                        "smoothing": 0.5,
                        "y_scale": "log",
                        "curve_style": "linear",
                        "show_total": false,
                        "max_lines": 10,
                        "default_window": "24h",
                    ]
                ]
            ]
        ]
        let parsed = TokenCurveScale.CurvePrefs.parse(fromMe: mePayload)
        XCTAssertEqual(parsed.smoothing, 0.5, accuracy: 0.001)
        XCTAssertEqual(parsed.yScale, .log)
        XCTAssertEqual(parsed.curveStyle, .linear)
        XCTAssertFalse(parsed.showTotal)
        XCTAssertEqual(parsed.maxLines, 10)
        XCTAssertEqual(parsed.defaultWindow, "24h")
        XCTAssertEqual(parsed.summary(isChinese: true), "对数 · 平滑 0.5 · 折线 · 无总计 · 24h")
        XCTAssertEqual(parsed.summary(isChinese: false), "Log · EMA 0.5 · Polyline · No total · 24h")

        let resetPayload = TokenCurveScale.patchMePayload(prefs: nil)
        let resetPrefs = resetPayload["prefs"] as? [String: Any]
        XCTAssertTrue(resetPrefs?["token_curve"] is NSNull)

        // Causal EMA smoothing: s[0]=100, s[1]=0.5*100+0.5*200=150, s[2]=0.5*150+0.5*100=125
        let smoothed = TokenCurveScale.smoothBuckets([100, 200, 100], smoothing: 0.5)
        XCTAssertEqual(smoothed[0], 100.0, accuracy: 0.01)
        XCTAssertEqual(smoothed[1], 150.0, accuracy: 0.01)
        XCTAssertEqual(smoothed[2], 125.0, accuracy: 0.01)

        // Linear / Sqrt / Log Y-axis transform ordering for mid-range value
        let yLin = TokenCurveScale.transformY(100, scaleMax: 10_000, yScale: .linear)
        let ySqrt = TokenCurveScale.transformY(100, scaleMax: 10_000, yScale: .sqrt)
        let yLog = TokenCurveScale.transformY(100, scaleMax: 10_000, yScale: .log)
        XCTAssertLessThan(yLin, ySqrt)
        XCTAssertLessThan(ySqrt, yLog)
        XCTAssertEqual(TokenCurveScale.formatTokens(1_500_000), "1.5M")
        XCTAssertEqual(TokenCurveScale.formatTokens(42_000), "42k")
        XCTAssertEqual(TokenCurveScale.nextScope(after: "6h"), "24h")
        XCTAssertEqual(TokenCurveScale.nextScope(after: "7d"), "6h")
    }

    // MARK: - 4. WorkspaceModels: Review Group Media (T-1043), Decision Branches (T-0999) & Roadmap

    func testBoardParsingAggregatesReviewGroupMediaAndDecisionBranches() {
        let boardJSON: [String: Any] = [
            "projects": [[
                "id": "prj_demo",
                "name": "ARK_Develop",
                "needs_you": [
                    "review_groups": [[
                        "id": "RG-401",
                        "title": "iOS 界面全面对齐交付组",
                        "review_kind": "acceptance",
                        "review_note": "请检查四 Tab 实拍截图",
                        "unread": true,
                        "importance": "p1",
                        "members": [[
                            "uid": "F-0401",
                            "tags": ["branch:移动端与桌面端"],
                            "media": [[
                                "id": 9001,
                                "url": "/api/media/9001/raw",
                                "thumb_url": "/api/media/9001/thumb",
                                "caption": "Home Feed Light",
                            ]],
                        ]],
                    ]],
                    "decisions": [[
                        "uid": "D-0950",
                        "title": "选择验收策略",
                        "type": "decision",
                        "status": "open",
                        "tags": ["branch:移动端与桌面端", "tag:ios"],
                        "branches": ["移动端与桌面端"],
                        "unread": false,
                    ]],
                ],
                "agents": [[
                    "id": "s_active_1",
                    "name": "ARK_iOS_Agent",
                    "status": "running",
                    "unit": "T-1100",
                ]],
            ]],
            "gpus": [["id": "gpu0", "name": "RTX 4090", "util": 62, "mem_used_gb": 12.5, "mem_total_gb": 24.0]],
            "devices": [["id": "pc-mac", "name": "Raymons-MacBook-Pro", "os": "darwin", "online": true]],
            "pulse": [
                "windows": [
                    "6h": [
                        "window_label": "6h",
                        "token_series": [
                            "sessions": [
                                ["id": "s_active_1", "label": "ARK_iOS", "buckets": [1200, 3400, 5600]],
                            ],
                        ],
                    ],
                ],
            ],
        ]

        let board = WorkspaceParsers.parseBoard(from: boardJSON)
        XCTAssertEqual(board.projects.count, 1)
        XCTAssertEqual(board.feedItems.count, 2)
        // Unread review group sorted first and aggregates member media (T-1043)
        let rg = board.feedItems[0]
        XCTAssertEqual(rg.uid, "RG-401")
        XCTAssertEqual(rg.targetKind, .reviewGroup)
        XCTAssertEqual(rg.media.count, 1)
        XCTAssertEqual(rg.media.first?.url, "/api/media/9001/raw")
        XCTAssertEqual(rg.branches, ["移动端与桌面端"])

        // Decision preserves research line branches (T-0999)
        let dec = board.feedItems[1]
        XCTAssertEqual(dec.uid, "D-0950")
        XCTAssertEqual(dec.branches, ["移动端与桌面端"])
        XCTAssertEqual(board.runningAgentCount, 1)
        XCTAssertEqual(board.onlineDeviceCount, 1)
        XCTAssertEqual(board.gpus.count, 1)
        XCTAssertEqual(board.gpus.first?.utilPct, 62)
        XCTAssertEqual(board.pulseWindows["6h"]?.totalTokens, 10_200)

        let opts = WorkspaceParsers.parseDecisionOptions(
            fromBody: "Context\n\n## Options\n- Option A: Native SwiftUI\n- Option B: WebView\n\n## Notes\nDone",
            explicit: nil
        )
        XCTAssertEqual(opts, ["Option A: Native SwiftUI", "Option B: WebView"])
    }

    func testRoadmapParsingSupportsCanonicalGoAndNestedLaneSchemas() {
        // Canonical Go /api/project/roadmap schema: wrapped under "roadmap" with lanes[].name + top-level points[]
        let canonical: [String: Any] = [
            "revision": 7,
            "roadmap": [
                "goal": "Align iOS and Android APK v2.5.3",
                "updated_at": "2026-12-28T02:00:00Z",
                "lanes": [
                    ["id": "lane_ios", "name": "iOS Native Alignment", "question": "Reach 1:1 parity", "now": "Wave E", "next": "Codex Review"],
                    ["id": "lane_rel", "name": "Release v2.5.3", "stalled_days": 3],
                ],
                "points": [
                    ["id": "pt_1", "lane": "lane_ios", "date": "2026-12-28", "kind": "ok", "label": "T-1100 4-Tab Shell", "units": ["T-1100", "T-1103"]],
                    ["id": "pt_2", "lane": "lane_rel", "date": "2026-12-29", "kind": "turn", "label": "P11 Final Gate", "units": [["uid": "T-1106"]]],
                ],
            ],
        ]
        let doc1 = WorkspaceParsers.parseRoadmap(from: canonical)
        XCTAssertEqual(doc1.revision, 7)
        XCTAssertEqual(doc1.goal, "Align iOS and Android APK v2.5.3")
        XCTAssertEqual(doc1.lanes.count, 2)
        XCTAssertEqual(doc1.lanes[0].name, "iOS Native Alignment")
        XCTAssertEqual(doc1.lanes[0].purpose, "Reach 1:1 parity")
        XCTAssertEqual(doc1.lanes[0].now, "Wave E")
        XCTAssertTrue(doc1.lanes[1].stalled)
        XCTAssertEqual(doc1.lanes[1].stalledDays, 3)
        XCTAssertEqual(doc1.points.count, 2)
        XCTAssertEqual(doc1.points[0].lane, "lane_ios")
        XCTAssertEqual(doc1.points[0].unitUids, ["T-1100", "T-1103"])
        XCTAssertEqual(doc1.points[1].unitUids, ["T-1106"])

        // Fallback nested schema: lanes[].title + lanes[].points[] + unit_uids
        let nested: [String: Any] = [
            "goal": "Nested Fallback Goal",
            "lanes": [[
                "id": "lane_a",
                "title": "Mobile Track",
                "stalled_days": 2,
                "points": [[
                    "id": "np_1",
                    "title": "Milestone A",
                    "date": "2026-12-28",
                    "unit_uids": ["T-1101"],
                ]],
            ]],
        ]
        let doc2 = WorkspaceParsers.parseRoadmap(from: nested)
        XCTAssertEqual(doc2.lanes.first?.name, "Mobile Track")
        XCTAssertTrue(doc2.lanes.first?.stalled == true)
        XCTAssertEqual(doc2.points.count, 1)
        XCTAssertEqual(doc2.points.first?.lane, "lane_a")
        XCTAssertEqual(doc2.points.first?.label, "Milestone A")
        XCTAssertEqual(doc2.points.first?.unitUids, ["T-1101"])
    }

    func testGpuParsingSupportsUtilAliasesAndNestedPulseServerSlots() {
        let boardWithNestedPulseGpus: [String: Any] = [
            "projects": [[
                "id": "prj_demo",
                "name": "ARK_Develop",
                "needs_you": [:],
                "pulse": [
                    "gpu": [
                        "servers": [[
                            "name": "gpu-node-a",
                            "gpus": [
                                ["index": 0, "name": "RTX 4090 #0", "util_pct": 88, "mem_used_mb": 16384, "mem_total_mb": 24576, "ours": true],
                                ["index": 1, "name": "RTX 4090 #1", "utilization_pct": 42, "memory_used_mb": 8192, "memory_total_mb": 24576, "state": "free"],
                            ],
                        ]],
                    ],
                ],
            ]],
        ]
        let board = WorkspaceParsers.parseBoard(from: boardWithNestedPulseGpus)
        XCTAssertEqual(board.gpus.count, 2)
        XCTAssertEqual(board.gpus[0].host, "gpu-node-a")
        XCTAssertEqual(board.gpus[0].utilPct, 88)
        XCTAssertEqual(board.gpus[0].memUsedGB, 16.0, accuracy: 0.05)
        XCTAssertEqual(board.gpus[0].memTotalGB, 24.0, accuracy: 0.05)
        XCTAssertTrue(board.gpus[0].ownedByMe)
        XCTAssertEqual(board.gpus[1].utilPct, 42)
        XCTAssertEqual(board.gpus[1].memUsedGB, 8.0, accuracy: 0.05)
        XCTAssertFalse(board.gpus[1].ownedByMe)

        // Direct "util" alias
        let direct = WorkspaceParsers.parseGpus([
            ["id": "g0", "name": "RTX 4090", "util": 68, "mem_used_gb": 16.4, "mem_total_gb": 24.0],
        ])
        XCTAssertEqual(direct.first?.utilPct, 68)
    }

    func testRoadmapPortraitLayoutBuildsColumnsDateBandsEdgesAndStalledTails() {
        let doc = WorkspaceParsers.parseRoadmap(from: [
            "roadmap": [
                "revision": 14,
                "goal": "Align iOS & Android",
                "lanes": [
                    ["id": "l_active", "name": "iOS Track", "now": "Testing", "next": "Ship", "color_index": 0, "stalled": false],
                    ["id": "l_stalled", "name": "Release Track", "now": "Waiting", "next": "Audit", "color_index": 2, "stalled": true, "stalled_days": 5],
                ],
                "points": [
                    ["id": "p1", "lane": "l_active", "date": "2026-12-20", "kind": "start", "label": "Kickoff"],
                    ["id": "p2", "lane": "l_active", "date": "2026-12-24", "kind": "ok", "label": "Wave A", "from": ["p1"], "owner": true],
                    ["id": "p2b", "lane": "l_active", "branch": 1, "branch_name": "Side", "branch_status": "active", "date": "2026-12-24", "kind": "turn", "label": "Spike", "from": ["p1"]],
                    ["id": "p3", "lane": "l_stalled", "date": "2026-12-22", "kind": "ok", "label": "Blocked Gate", "stalled": true],
                ],
            ],
        ])
        let full = RoadmapPortraitLayout.build(doc: doc)
        XCTAssertFalse(full.singleLaneMode)
        XCTAssertEqual(full.columns.count, 2)
        XCTAssertEqual(full.bands.count, 3)
        XCTAssertEqual(full.points.count, 4)
        XCTAssertTrue(full.points.first(where: { $0.point.id == "p2" })?.point.owner == true)
        XCTAssertTrue(full.edges.contains(where: { $0.fromId == "p1" && $0.toId == "p2" && $0.isMain }))
        XCTAssertTrue(full.hasStalled)
        XCTAssertTrue(full.hasActiveBranchTail)
        XCTAssertTrue(full.tails.contains(where: { $0.laneId == "l_active" && !$0.isBranch && !$0.stalled }))
        XCTAssertTrue(full.tails.contains(where: { $0.laneId == "l_stalled" && $0.stalled && $0.stalledDays == 5 }))

        // Single-lane mode expands side branch into its own track column
        let single = RoadmapPortraitLayout.build(doc: doc, selectedLaneId: "l_active")
        XCTAssertTrue(single.singleLaneMode)
        XCTAssertEqual(single.columns.count, 2)
        XCTAssertEqual(single.columns[1].name, "Side")
    }

    // MARK: - 5. WorkspaceApiClient Real Server Wire-Contract Tests

    func testWorkspaceApiClientUsesRealServerWireContracts() async throws {
        let log = RequestLog()
        WorkspaceStubURLProtocol.box.set { request in
            let url = request.url!
            let path = url.path + (url.query.map { "?\($0)" } ?? "")
            var bodyStr = ""
            if let d = request.httpBody {
                bodyStr = String(data: d, encoding: .utf8) ?? ""
            } else if let stream = request.httpBodyStream {
                stream.open()
                var buf = [UInt8](repeating: 0, count: 4096)
                var acc = Data()
                while stream.hasBytesAvailable {
                    let n = stream.read(&buf, maxLength: buf.count)
                    if n > 0 { acc.append(buf, count: n) } else { break }
                }
                stream.close()
                bodyStr = String(data: acc, encoding: .utf8) ?? ""
            }
            log.append(request.httpMethod ?? "GET", path, bodyStr)

            let payload: [String: Any]
            if path.hasPrefix("/api/agent-sessions/s_1/transcript") {
                payload = ["items": [["id": "m1", "role": "assistant", "text": "Ready"]]]
            } else if path.hasPrefix("/api/chat") {
                payload = ["messages": [["id": "c1", "role": "assistant", "content": "Hello from ARK"]]]
            } else {
                payload = ["ok": true]
            }
            let data = try JSONSerialization.data(withJSONObject: payload)
            let resp = HTTPURLResponse(url: url, statusCode: 200, httpVersion: nil, headerFields: ["Content-Type": "application/json"])!
            return (resp, data)
        }

        let client = makeClient()
        try await client.markSeen(keys: ["u:T-1100"], projectId: "prj_demo")
        let transcript = try await client.getAgentSessionTranscript(sessionId: "s_1", projectId: "prj_demo")
        try await client.sendSessionMessage(sessionId: "s_1", projectId: "prj_demo", body: "Continue")
        let chat = try await client.getAssistantMessages(projectId: "prj_demo")
        _ = try await client.patchMeTokenCurve(TokenCurveScale.CurvePrefs(smoothing: 0.5, yScale: .log))

        let seenRequests = log.snapshot()
        XCTAssertEqual(transcript.first?.body, "Ready")
        XCTAssertEqual(chat.first?.text, "Hello from ARK")
        XCTAssertTrue(seenRequests.contains { $0.0 == "POST" && $0.1 == "/api/needs/seen" && $0.2.contains("\"items\"") && $0.2.contains("\"opened\"") })
        XCTAssertTrue(seenRequests.contains { $0.0 == "GET" && $0.1 == "/api/agent-sessions/s_1/transcript?tail=80" })
        XCTAssertTrue(seenRequests.contains { $0.0 == "POST" && $0.1 == "/api/agent-sessions/s_1/steer" && $0.2.contains("\"text\"") })
        XCTAssertTrue(seenRequests.contains { $0.0 == "GET" && $0.1 == "/api/chat?limit=40" })
        XCTAssertTrue(seenRequests.contains { $0.0 == "PATCH" && $0.1 == "/api/me" && $0.2.contains("\"token_curve\"") })
    }
}
