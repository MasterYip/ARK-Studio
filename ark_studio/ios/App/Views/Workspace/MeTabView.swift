// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
import ArkCore

/// Native "Me" Tab aligned 1:1 with Android `SimpleMePage.java` + `HomeMonitorDeck.java` +
/// `TokenCurveView.java` + `T-1072`:
/// - Top bar: `☰` + `我的`, clean Refresh (`↻`) + Switch Server icons.
/// - Profile Header card: 44pt avatar, username `▾`, compact host + green permission pill,
///   right-aligned soft-blue project scope pill (`所有工程 ▾` / `#Project ▾`).
/// - Quick Access card: single rounded card housing 3 inner centered sub-cards (`历史` / `收藏夹` / `队列`).
/// - Board card (`看板`): 6-cell KPI grid (`审批/验收/决策/回复/指派/智能体`), Monitor Deck
///   segmented tabs (`智能体` / `GPU` / `设备`) with collapse chevron, `列表 / 曲线 / 泳道` switcher +
///   total token badge, embedded `TokenCurveChartView` with in-chart `6h ••••` scope pill & 2-col legend.
/// - Common Settings card — STRICTLY 5 ITEMS per `T-1072`:
///   1. Experience Mode (`默认 | 高级 | Web` blue capsule pills)
///   2. Feed Layout (`阅读流 | 瀑布流` blue capsule pills)
///   3. Appearance (`跟随系统 / 浅色 / 深色 >`)
///   4. Font Size (`紧凑 / 小 / 标准 / 大 >`)
///   5. All Workspace Settings (`WorkspaceSettingsView`, hosting Token Curve 6-param sync)
public struct MeTabView: View {
    public enum DeckTab: String, CaseIterable, Identifiable {
        case agents
        case gpu
        case devices
        public var id: String { rawValue }
    }

    public enum AgentViewMode: String, CaseIterable, Identifiable {
        case list
        case curve
        case lanes
        public var id: String { rawValue }
    }

    @ObservedObject var coordinator: AppCoordinator
    @ObservedObject var store: WorkspaceStore
    @ObservedObject var prefs: ArkAppPreferences
    public let onOpenMenu: () -> Void
    public let onOpenWeb: () -> Void
    public let onOpenAppSettings: () -> Void
    public let openWorkspaceSettingsInitially: Bool
    public let openTokenCurveDialogInitially: Bool

    @Environment(\.colorScheme) private var scheme

    @State private var showWorkspaceSettings: Bool
    @State private var showHistorySheet = false
    @State private var showBookmarksSheet = false
    @State private var showQueueSheet = false
    @State private var showSignOutConfirm = false
    @State private var detailUidTarget: String?
    @State private var deckTab: DeckTab = .agents
    @State private var agentViewMode: AgentViewMode = .curve
    @State private var deckExpanded: Bool = true

    public init(
        coordinator: AppCoordinator,
        store: WorkspaceStore,
        prefs: ArkAppPreferences,
        onOpenMenu: @escaping () -> Void,
        onOpenWeb: @escaping () -> Void,
        onOpenAppSettings: @escaping () -> Void,
        openWorkspaceSettingsInitially: Bool = false,
        openTokenCurveDialogInitially: Bool = false
    ) {
        self.coordinator = coordinator
        self.store = store
        self.prefs = prefs
        self.onOpenMenu = onOpenMenu
        self.onOpenWeb = onOpenWeb
        self.onOpenAppSettings = onOpenAppSettings
        self.openWorkspaceSettingsInitially = openWorkspaceSettingsInitially
        self.openTokenCurveDialogInitially = openTokenCurveDialogInitially
        self._showWorkspaceSettings = State(initialValue: openWorkspaceSettingsInitially || openTokenCurveDialogInitially)
    }

    private var scopedFeedItems: [FeedItem] {
        guard !store.selectedProjectId.isEmpty else { return store.board.feedItems }
        return store.board.feedItems.filter { $0.projectId.isEmpty || $0.projectId == store.selectedProjectId }
    }

    private var approvalCount: Int { scopedFeedItems.filter { $0.kind == "approval" }.count }
    private var acceptanceCount: Int { scopedFeedItems.filter { $0.kind == "acceptance" }.count }
    private var decisionCount: Int { scopedFeedItems.filter { $0.kind == "decision" }.count }

    private var compactHost: String {
        if let url = URL(string: store.server.serverUrl), let host = url.host {
            if let port = url.port {
                return "\(host):\(port)"
            }
            return host
        }
        return store.server.serverUrl
            .replacingOccurrences(of: "https://", with: "")
            .replacingOccurrences(of: "http://", with: "")
            .trimmingCharacters(in: CharacterSet(charactersIn: "/"))
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        VStack(spacing: 0) {
            // Top bar matching Android SimpleMePage: [☰] 我的       [↻] [Server]
            HStack(spacing: 10) {
                Button(action: onOpenMenu) {
                    Image(systemName: "line.3.horizontal")
                        .font(.system(size: 18, weight: .semibold))
                        .foregroundStyle(p.title)
                        .frame(width: 34, height: 34)
                }
                .buttonStyle(.plain)

                Text(NSLocalizedString("nav_me", comment: ""))
                    .font(.system(size: 19, weight: .bold))
                    .foregroundStyle(p.title)

                Spacer()

                Button {
                    Task {
                        await store.refreshAll(prefs: prefs, fresh: true)
                        await store.refreshAuxiliary()
                    }
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 16.5, weight: .regular))
                        .foregroundStyle(p.muted)
                        .frame(width: 34, height: 34)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(NSLocalizedString("action_refresh", comment: ""))

                Button {
                    coordinator.closeWorkspace()
                } label: {
                    Image(systemName: "tray")
                        .font(.system(size: 16.5, weight: .regular))
                        .foregroundStyle(p.muted)
                        .frame(width: 34, height: 34)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(NSLocalizedString("switch_server", comment: ""))
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 8)
            .background(p.chrome)

            ArkHairline()

            ScrollView {
                LazyVStack(spacing: 10) {
                    profileCard(palette: p)
                    quickAccessCard(palette: p)
                    boardCard(palette: p)
                    commonSettingsCard(palette: p)
                    accountFooterCard(palette: p)
                }
                .padding(.vertical, 10)
                .padding(.horizontal, 12)
            }
            .refreshable {
                await store.refreshAll(prefs: prefs, fresh: true)
                await store.refreshAuxiliary()
            }
        }
        .background(p.canvas)
        .task {
            await store.refreshAuxiliary()
        }
        .onChange(of: openWorkspaceSettingsInitially) { newVal in
            if newVal { showWorkspaceSettings = true }
        }
        .onChange(of: openTokenCurveDialogInitially) { newVal in
            if newVal { showWorkspaceSettings = true }
        }
        .fullScreenCover(isPresented: $showWorkspaceSettings) {
            WorkspaceSettingsView(
                store: store,
                prefs: prefs,
                openTokenCurveInitially: openTokenCurveDialogInitially,
                onOpenWeb: onOpenWeb,
                onOpenAppSettings: onOpenAppSettings
            )
        }
        .sheet(isPresented: $showHistorySheet) {
            reviewHistorySheet(palette: p)
        }
        .sheet(isPresented: $showBookmarksSheet) {
            bookmarksSheet(palette: p)
        }
        .sheet(isPresented: $showQueueSheet) {
            queueJobsSheet(palette: p)
        }
        .alert(NSLocalizedString("action_sign_out", comment: ""), isPresented: $showSignOutConfirm) {
            Button(NSLocalizedString("action_cancel", comment: ""), role: .cancel) {}
            Button(NSLocalizedString("action_sign_out", comment: ""), role: .destructive) {
                Task { await coordinator.signOutKeepingServer(store.server) }
            }
        } message: {
            Text(String(format: NSLocalizedString("me_sign_out_confirm", comment: ""), store.server.serverUrl))
        }
        .fullScreenCover(isPresented: Binding(
            get: { detailUidTarget != nil },
            set: { if !$0 { detailUidTarget = nil } }
        )) {
            if let uid = detailUidTarget {
                NavigationStack {
                    UnitDetailView(
                        store: store,
                        prefs: prefs,
                        uid: uid,
                        projectId: store.effectiveProjectId,
                        onOpenWeb: onOpenWeb
                    )
                }
            }
        }
    }

    // MARK: - 1. Compact Profile Card (matches SimpleMePage.buildCompactProfileCard)

    private func profileCard(palette p: ArkPalette) -> some View {
        HStack(alignment: .center, spacing: 11) {
            ArkAvatarCircle(name: store.displayUserName, size: 42)

            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 4) {
                    Text(store.displayUserName)
                        .font(.system(size: 17.5, weight: .bold))
                        .foregroundStyle(p.title)
                        .lineLimit(1)
                    Image(systemName: "arrowtriangle.down.fill")
                        .font(.system(size: 7))
                        .foregroundStyle(p.title.opacity(0.75))
                }

                HStack(spacing: 6) {
                    Text(compactHost)
                        .font(.system(size: 12))
                        .foregroundStyle(p.muted)
                        .lineLimit(1)
                        .truncationMode(.tail)

                    Text(NSLocalizedString(store.session.isReadOnly ? "perm_read_only" : "perm_full", comment: ""))
                        .font(.system(size: 10.5, weight: .medium))
                        .foregroundStyle(store.session.isReadOnly ? p.roleBase(.warn) : p.roleBase(.ok))
                        .padding(.horizontal, 7)
                        .padding(.vertical, 2)
                        .background(store.session.isReadOnly ? p.roleBg(.warn) : p.roleBg(.ok))
                        .clipShape(Capsule())
                        .fixedSize(horizontal: true, vertical: false)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)

            projectScopePill(palette: p)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .background(p.surface)
        .clipShape(RoundedRectangle(cornerRadius: 16))
        .overlay(RoundedRectangle(cornerRadius: 16).stroke(p.hairline, lineWidth: 1))
    }

    private func projectScopePill(palette p: ArkPalette) -> some View {
        let label = store.selectedProjectId.isEmpty
            ? NSLocalizedString("all_projects", comment: "")
            : "#\(store.effectiveProjectName)"
        return Menu {
            Button(NSLocalizedString("all_projects", comment: "")) {
                store.selectedProjectId = ""
            }
            ForEach(store.board.projects) { proj in
                Button("#\(proj.name)") {
                    store.selectedProjectId = proj.id
                }
            }
        } label: {
            HStack(spacing: 4) {
                Text(label)
                    .font(.system(size: 12.5, weight: .medium))
                    .foregroundStyle(p.blue)
                    .lineLimit(1)
                Image(systemName: "arrowtriangle.down.fill")
                    .font(.system(size: 6.5))
                    .foregroundStyle(p.blue)
            }
            .padding(.horizontal, 11)
            .padding(.vertical, 6)
            .background(p.blueSoft)
            .clipShape(Capsule())
        }
        .fixedSize(horizontal: true, vertical: false)
    }

    // MARK: - 2. Quick Access 3-Column Card (History / Bookmarks / Queue)

    private func quickAccessCard(palette p: ArkPalette) -> some View {
        HStack(spacing: 8) {
            quickTile(
                icon: "clock.arrow.circlepath",
                title: NSLocalizedString("me_history_short", comment: ""),
                subtitle: NSLocalizedString("me_history_sub", comment: ""),
                tint: p.roleBase(.info),
                bg: p.roleBg(.info),
                palette: p
            ) {
                showHistorySheet = true
            }

            quickTile(
                icon: "star.fill",
                title: NSLocalizedString("me_bookmarks_title", comment: ""),
                subtitle: NSLocalizedString("me_bookmarks_sub", comment: ""),
                tint: p.roleBase(.warn),
                bg: p.roleBg(.warn),
                palette: p
            ) {
                showBookmarksSheet = true
            }

            quickTile(
                icon: "cpu",
                title: NSLocalizedString("me_queue_title", comment: ""),
                subtitle: NSLocalizedString("me_queue_sub", comment: ""),
                tint: p.roleBase(.assigned),
                bg: p.roleBg(.assigned),
                palette: p
            ) {
                showQueueSheet = true
            }
        }
        .padding(10)
        .background(p.surface)
        .clipShape(RoundedRectangle(cornerRadius: 16))
        .overlay(RoundedRectangle(cornerRadius: 16).stroke(p.hairline, lineWidth: 1))
    }

    private func quickTile(
        icon: String,
        title: String,
        subtitle: String,
        tint: Color,
        bg: Color,
        palette p: ArkPalette,
        action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            VStack(spacing: 6) {
                Image(systemName: icon)
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(tint)
                    .frame(width: 36, height: 36)
                    .background(bg)
                    .clipShape(Circle())

                Text(title)
                    .font(.system(size: 15, weight: .bold))
                    .foregroundStyle(p.title)
                    .lineLimit(1)

                Text(subtitle)
                    .font(.system(size: 11.5))
                    .foregroundStyle(p.muted)
                    .lineLimit(1)
                    .truncationMode(.tail)
            }
            .frame(maxWidth: .infinity)
            .padding(.horizontal, 6)
            .padding(.vertical, 12)
            .background(p.nestedReplyBg)
            .clipShape(RoundedRectangle(cornerRadius: 12))
        }
        .buttonStyle(.plain)
    }

    // MARK: - 3. Board Card (`看板` + 6-Cell KPI Grid + HomeMonitorDeck + TokenCurveChartView)

    private func boardCard(palette p: ArkPalette) -> some View {
        let activeSeries = store.board.pulseWindows[store.activePulseScope]
            ?? store.board.pulseWindows[TokenCurveScale.defaultScope]

        return VStack(alignment: .leading, spacing: 10) {
            // Card header: "看板" + project scope pill
            HStack {
                Text(NSLocalizedString("me_global_board", comment: ""))
                    .font(.system(size: 18, weight: .bold))
                    .foregroundStyle(p.title)
                Spacer()
                projectScopePill(palette: p)
            }

            // 6-Cell KPI Grid (2 rows × 3 columns, exact match to Android SimpleMePage)
            VStack(spacing: 7) {
                HStack(spacing: 7) {
                    kpiCell(icon: "checkmark", label: NSLocalizedString("simple_tab_approval", comment: ""), count: approvalCount, palette: p)
                    kpiCell(icon: "square.stack.3d.up", label: NSLocalizedString("simple_tab_accept", comment: ""), count: acceptanceCount, palette: p)
                    kpiCell(icon: "questionmark.circle", label: NSLocalizedString("simple_tab_decision", comment: ""), count: decisionCount, palette: p)
                }
                HStack(spacing: 7) {
                    kpiCell(icon: "bubble.left", label: NSLocalizedString("board_replies", comment: ""), count: store.board.unreadReplyCount, palette: p)
                    kpiCell(icon: "person", label: NSLocalizedString("board_assigned", comment: ""), count: store.board.unreadMentionCount, palette: p)
                    kpiCell(icon: "play", label: NSLocalizedString("board_agents", comment: ""), count: store.board.runningAgentCount, palette: p)
                }
            }

            ArkHairline()
                .padding(.vertical, 2)

            // HomeMonitorDeck Segment Tabs: [• 智能体 N | • GPU N | • 设备 N]  ▾
            HStack(spacing: 6) {
                HStack(spacing: 2) {
                    deckSegmentButton(
                        tab: .agents,
                        label: "\(NSLocalizedString("board_agents", comment: "")) \(store.board.runningAgentCount)",
                        dotColor: store.board.runningAgentCount > 0 ? p.roleBase(.running) : p.muted,
                        palette: p
                    )
                    deckSegmentButton(
                        tab: .gpu,
                        label: "\(NSLocalizedString("board_gpus", comment: "")) \(store.board.gpus.count)",
                        dotColor: store.board.gpus.isEmpty ? p.muted : p.roleBase(.comment),
                        palette: p
                    )
                    deckSegmentButton(
                        tab: .devices,
                        label: "\(NSLocalizedString("board_devices", comment: "")) \(store.board.onlineDeviceCount)",
                        dotColor: store.board.onlineDeviceCount > 0 ? p.roleBase(.ok) : p.muted,
                        palette: p
                    )
                }
                .padding(2)
                .background(p.nestedReplyBg)
                .clipShape(RoundedRectangle(cornerRadius: 10))

                Button {
                    withAnimation(.easeInOut(duration: 0.18)) {
                        deckExpanded.toggle()
                    }
                } label: {
                    Image(systemName: deckExpanded ? "arrowtriangle.down.fill" : "arrowtriangle.right.fill")
                        .font(.system(size: 8))
                        .foregroundStyle(p.muted)
                        .frame(width: 24, height: 28)
                }
                .buttonStyle(.plain)
            }

            if deckExpanded {
                switch deckTab {
                case .agents:
                    agentsDeckContent(series: activeSeries, palette: p)
                case .gpu:
                    gpuDeckContent(palette: p)
                case .devices:
                    devicesDeckContent(palette: p)
                }
            }
        }
        .padding(14)
        .background(p.surface)
        .clipShape(RoundedRectangle(cornerRadius: 16))
        .overlay(RoundedRectangle(cornerRadius: 16).stroke(p.hairline, lineWidth: 1))
    }

    private func kpiCell(icon: String, label: String, count: Int, palette p: ArkPalette) -> some View {
        HStack(spacing: 5) {
            Image(systemName: icon)
                .font(.system(size: 12, weight: .medium))
                .foregroundStyle(count > 0 ? p.title : p.muted)
            Text(label)
                .font(.system(size: 13))
                .foregroundStyle(count > 0 ? p.title : p.muted)
                .lineLimit(1)
            Spacer(minLength: 2)
            Text("\(count)")
                .font(.system(size: 14.5, weight: count > 0 ? .bold : .medium))
                .foregroundStyle(count > 0 ? p.title : p.muted)
        }
        .padding(.horizontal, 9)
        .padding(.vertical, 9)
        .frame(maxWidth: .infinity)
        .background(p.nestedReplyBg)
        .clipShape(RoundedRectangle(cornerRadius: 10))
    }

    private func deckSegmentButton(tab: DeckTab, label: String, dotColor: Color, palette p: ArkPalette) -> some View {
        let active = (deckTab == tab)
        return Button {
            deckTab = tab
            deckExpanded = true
        } label: {
            HStack(spacing: 5) {
                Circle()
                    .fill(dotColor)
                    .frame(width: 6, height: 6)
                Text(label)
                    .font(.system(size: 13, weight: active ? .bold : .medium))
                    .foregroundStyle(active ? p.blue : p.title)
                    .lineLimit(1)
            }
            .frame(maxWidth: .infinity)
            .padding(.vertical, 7)
            .padding(.horizontal, 6)
            .background(active ? p.blueSoft : Color.clear)
            .clipShape(RoundedRectangle(cornerRadius: 8))
            .overlay(
                RoundedRectangle(cornerRadius: 8)
                    .stroke(active ? p.brandBlue : Color.clear, lineWidth: 1)
            )
        }
        .buttonStyle(.plain)
    }

    @ViewBuilder
    private func agentsDeckContent(series: TokenCurveScale.WindowSeries?, palette p: ArkPalette) -> some View {
        // Sub-toolbar: [列表] [曲线] [泳道]         [1.3M]
        HStack(spacing: 6) {
            agentModePill(.list, title: NSLocalizedString("board_view_list", comment: ""), palette: p)
            agentModePill(.curve, title: NSLocalizedString("board_view_curve", comment: ""), palette: p)
            agentModePill(.lanes, title: NSLocalizedString("board_view_lanes", comment: ""), palette: p)

            Spacer()

            if let total = series?.totalTokens {
                Text(TokenCurveScale.formatTokens(total))
                    .font(.system(size: 12.5, weight: .semibold))
                    .foregroundStyle(p.muted)
                    .padding(.horizontal, 10)
                    .padding(.vertical, 4)
                    .background(p.nestedReplyBg)
                    .clipShape(Capsule())
            }
        }

        switch agentViewMode {
        case .curve:
            TokenCurveChartView(
                series: series,
                curvePrefs: prefs.curvePrefs,
                activeScope: Binding(
                    get: { store.activePulseScope },
                    set: { store.activePulseScope = $0 }
                )
            )
        case .list:
            VStack(spacing: 6) {
                if store.board.sessions.isEmpty {
                    Text(NSLocalizedString("simple_msg_no_sessions", comment: ""))
                        .font(.system(size: 12.5))
                        .foregroundStyle(p.muted)
                        .frame(maxWidth: .infinity, minHeight: 56)
                } else {
                    ForEach(store.board.sessions.prefix(5)) { s in
                        HStack(spacing: 8) {
                            Circle()
                                .fill(s.isRunning ? p.roleBase(.running) : p.muted)
                                .frame(width: 7, height: 7)
                            Text(s.title)
                                .font(.system(size: 13, weight: .semibold))
                                .foregroundStyle(p.title)
                                .lineLimit(1)
                            Spacer()
                            if !s.taskRef.isEmpty {
                                ArkStatusChip(s.taskRef, foreground: p.blue, background: p.blueSoft, fontSize: 10.5)
                            }
                        }
                        .padding(.horizontal, 10)
                        .padding(.vertical, 8)
                        .background(p.nestedReplyBg)
                        .clipShape(RoundedRectangle(cornerRadius: 9))
                    }
                }
            }
        case .lanes:
            VStack(spacing: 7) {
                if let lines = series?.lines, !lines.isEmpty {
                    let maxTot = max(1, lines.map(\.total).max() ?? 1)
                    ForEach(Array(lines.prefix(5).enumerated()), id: \.element.id) { idx, line in
                        let col = TokenCurveChartView.color(at: idx)
                        VStack(alignment: .leading, spacing: 3) {
                            HStack {
                                Text(line.label)
                                    .font(.system(size: 12, weight: .medium))
                                    .foregroundStyle(p.title)
                                    .lineLimit(1)
                                Spacer()
                                Text(TokenCurveScale.formatTokens(line.total))
                                    .font(.system(size: 11.5, weight: .semibold))
                                    .foregroundStyle(p.muted)
                            }
                            GeometryReader { g in
                                ZStack(alignment: .leading) {
                                    Capsule().fill(p.hairline)
                                    Capsule().fill(col).frame(width: max(6, g.size.width * CGFloat(line.total) / CGFloat(maxTot)))
                                }
                            }
                            .frame(height: 6)
                        }
                    }
                } else {
                    Text(NSLocalizedString("token_curve_empty", comment: ""))
                        .font(.system(size: 12.5))
                        .foregroundStyle(p.muted)
                        .frame(maxWidth: .infinity, minHeight: 56)
                }
            }
        }
    }

    private func agentModePill(_ mode: AgentViewMode, title: String, palette p: ArkPalette) -> some View {
        let active = (agentViewMode == mode)
        return Button {
            agentViewMode = mode
        } label: {
            Text(title)
                .font(.system(size: 12.5, weight: active ? .semibold : .regular))
                .foregroundStyle(active ? p.blue : p.muted)
                .padding(.horizontal, 11)
                .padding(.vertical, 4.5)
                .background(active ? p.blueSoft : p.nestedReplyBg)
                .clipShape(Capsule())
                .overlay(Capsule().stroke(active ? p.brandBlue : Color.clear, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }

    private func gpuDeckContent(palette p: ArkPalette) -> some View {
        VStack(spacing: 8) {
            if store.board.gpus.isEmpty {
                Text("—")
                    .font(.system(size: 13))
                    .foregroundStyle(p.muted)
                    .frame(maxWidth: .infinity, minHeight: 56)
            } else {
                ForEach(store.board.gpus) { gpu in
                    VStack(alignment: .leading, spacing: 5) {
                        HStack(spacing: 8) {
                            Text("\(gpu.host) · \(gpu.name)")
                                .font(.system(size: 13, weight: .semibold))
                                .foregroundStyle(p.title)
                                .lineLimit(1)
                            Spacer()
                            Text("\(gpu.utilPct)%")
                                .font(.system(size: 13, weight: .bold))
                                .foregroundStyle(gpu.utilPct > 85 ? p.roleBase(.warn) : p.roleBase(.ok))
                            if gpu.memTotalGB > 0 {
                                Text(String(format: "%.1f/%.0fG", gpu.memUsedGB, gpu.memTotalGB))
                                    .font(.system(size: 11.5))
                                    .foregroundStyle(p.muted)
                            }
                        }
                        GeometryReader { g in
                            ZStack(alignment: .leading) {
                                Capsule().fill(p.hairline)
                                Capsule()
                                    .fill(gpu.utilPct > 85 ? p.roleBase(.warn) : p.roleBase(.ok))
                                    .frame(width: max(4, g.size.width * CGFloat(min(100, max(0, gpu.utilPct))) / 100.0))
                            }
                        }
                        .frame(height: 6)
                    }
                    .padding(10)
                    .background(p.nestedReplyBg)
                    .clipShape(RoundedRectangle(cornerRadius: 10))
                }
            }
        }
    }

    private func devicesDeckContent(palette p: ArkPalette) -> some View {
        VStack(spacing: 7) {
            if store.board.devices.isEmpty {
                Text("—")
                    .font(.system(size: 13))
                    .foregroundStyle(p.muted)
                    .frame(maxWidth: .infinity, minHeight: 56)
            } else {
                ForEach(store.board.devices) { dev in
                    HStack(spacing: 8) {
                        Circle()
                            .fill(dev.online ? p.roleBase(.ok) : p.muted)
                            .frame(width: 8, height: 8)
                        Text(dev.name)
                            .font(.system(size: 13.5, weight: .medium))
                            .foregroundStyle(p.title)
                            .lineLimit(1)
                        Spacer()
                        if !dev.os.isEmpty {
                            Text(dev.os)
                                .font(.system(size: 12))
                                .foregroundStyle(p.muted)
                        }
                    }
                    .padding(.horizontal, 10)
                    .padding(.vertical, 9)
                    .background(p.nestedReplyBg)
                    .clipShape(RoundedRectangle(cornerRadius: 10))
                }
            }
        }
    }

    // MARK: - 4. Common Settings Card (STRICTLY 5 ITEMS per T-1072, Android blue-capsule pills)

    private func commonSettingsCard(palette p: ArkPalette) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(NSLocalizedString("simple_me_settings_heading", comment: ""))
                .font(.system(size: 17, weight: .bold))
                .foregroundStyle(p.title)
                .padding(.horizontal, 14)
                .padding(.top, 14)
                .padding(.bottom, 10)

            // Row 1: Experience Mode (默认 | 高级 | Web)
            HStack {
                Text(NSLocalizedString("ui_mode_label", comment: ""))
                    .font(.system(size: 15.5))
                    .foregroundStyle(p.title)
                Spacer(minLength: 8)
                ArkSegmentPillGroup(
                    options: [
                        (ExperienceMode.default, NSLocalizedString("ui_mode_default", comment: "")),
                        (ExperienceMode.advanced, NSLocalizedString("ui_mode_advanced", comment: "")),
                        (ExperienceMode.web, NSLocalizedString("ui_mode_web", comment: "")),
                    ],
                    selection: $prefs.experienceMode
                )
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)

            ArkHairline().padding(.horizontal, 14)

            // Row 2: Feed Card Style (阅读流 | 瀑布流)
            HStack {
                Text(NSLocalizedString("ui_mode_feed_layout", comment: ""))
                    .font(.system(size: 15.5))
                    .foregroundStyle(p.title)
                Spacer(minLength: 8)
                ArkSegmentPillGroup(
                    options: [
                        (FeedLayoutMode.zhihu, NSLocalizedString("simple_me_layout_zhihu_short", comment: "")),
                        (FeedLayoutMode.waterfall, NSLocalizedString("simple_me_layout_waterfall_short", comment: "")),
                    ],
                    selection: $prefs.feedLayout
                )
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)

            ArkHairline().padding(.horizontal, 14)

            // Row 3: Appearance (System / Light / Dark)
            Menu {
                Button(NSLocalizedString("language_follow_system", comment: "")) { prefs.appearance = .system }
                Button(NSLocalizedString("prefs_light", comment: "")) { prefs.appearance = .light }
                Button(NSLocalizedString("prefs_dark", comment: "")) { prefs.appearance = .dark }
            } label: {
                settingsNavRow(
                    title: NSLocalizedString("simple_me_appearance", comment: ""),
                    value: appearanceLabel(prefs.appearance),
                    palette: p
                )
            }

            ArkHairline().padding(.horizontal, 14)

            // Row 4: Font Size
            Menu {
                Button(NSLocalizedString("font_size_compact", comment: "")) { prefs.fontSize = .compact }
                Button(NSLocalizedString("font_size_small", comment: "")) { prefs.fontSize = .small }
                Button(NSLocalizedString("font_size_normal", comment: "")) { prefs.fontSize = .normal }
                Button(NSLocalizedString("font_size_large", comment: "")) { prefs.fontSize = .large }
            } label: {
                settingsNavRow(
                    title: NSLocalizedString("font_size_label", comment: ""),
                    value: fontSizeLabel(prefs.fontSize),
                    palette: p
                )
            }

            ArkHairline().padding(.horizontal, 14)

            // Row 5: All Workspace Settings (ONLY entry to WorkspaceSettingsView & Token Curve settings per T-1072)
            Button {
                showWorkspaceSettings = true
            } label: {
                settingsNavRow(
                    title: NSLocalizedString("simple_me_all_settings", comment: ""),
                    value: "",
                    palette: p
                )
            }
            .buttonStyle(.plain)
        }
        .background(p.surface)
        .clipShape(RoundedRectangle(cornerRadius: 16))
        .overlay(RoundedRectangle(cornerRadius: 16).stroke(p.hairline, lineWidth: 1))
    }

    private func settingsNavRow(title: String, value: String, palette p: ArkPalette) -> some View {
        HStack {
            Text(title)
                .font(.system(size: 15.5))
                .foregroundStyle(p.title)
            Spacer()
            if !value.isEmpty {
                Text(value)
                    .font(.system(size: 14))
                    .foregroundStyle(p.muted)
            }
            Image(systemName: "chevron.right")
                .font(.system(size: 12.5, weight: .semibold))
                .foregroundStyle(p.muted)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 14)
        .contentShape(Rectangle())
    }

    // MARK: - 5. Account Footer

    private func accountFooterCard(palette p: ArkPalette) -> some View {
        VStack(spacing: 10) {
            HStack(spacing: 10) {
                ArkPillButton(
                    NSLocalizedString("app_settings", comment: ""),
                    systemImage: "gearshape",
                    foreground: p.title,
                    background: p.pillBg,
                    fontSize: 13.5,
                    height: 40,
                    action: onOpenAppSettings
                )
                ArkPillButton(
                    NSLocalizedString("switch_server", comment: ""),
                    systemImage: "server.rack",
                    foreground: p.blue,
                    background: p.blueSoft,
                    fontSize: 13.5,
                    height: 40
                ) {
                    coordinator.closeWorkspace()
                }
            }

            ArkPillButton(
                NSLocalizedString("action_sign_out", comment: ""),
                foreground: p.roleBase(.error),
                background: p.roleBg(.error),
                fontSize: 14,
                bold: true,
                height: 40
            ) {
                showSignOutConfirm = true
            }

            Text(String(
                format: NSLocalizedString("version_line_ios", comment: ""),
                coordinator.config.marketingVersion,
                coordinator.config.buildNumber
            ))
            .font(.system(size: 12))
            .foregroundStyle(p.muted)
            .padding(.top, 2)
        }
        .padding(14)
        .background(p.surface)
        .clipShape(RoundedRectangle(cornerRadius: 16))
        .overlay(RoundedRectangle(cornerRadius: 16).stroke(p.hairline, lineWidth: 1))
    }

    // MARK: - Auxiliary Sheets

    private func reviewHistorySheet(palette p: ArkPalette) -> some View {
        NavigationStack {
            List {
                if store.reviewHistory.isEmpty {
                    Text(NSLocalizedString("me_history_empty", comment: ""))
                        .foregroundStyle(p.muted)
                } else {
                    ForEach(store.reviewHistory) { h in
                        Button {
                            showHistorySheet = false
                            detailUidTarget = h.uid
                        } label: {
                            VStack(alignment: .leading, spacing: 4) {
                                HStack {
                                    Text(h.uid)
                                        .font(.system(size: 12, weight: .bold))
                                        .foregroundStyle(p.blue)
                                    Text(h.outcome)
                                        .font(.system(size: 11.5, weight: .medium))
                                        .foregroundStyle(p.muted)
                                    Spacer()
                                    if !h.at.isEmpty {
                                        Text(ArkTimeFormat.relative(h.at))
                                            .font(.system(size: 11))
                                            .foregroundStyle(p.muted)
                                    }
                                }
                                Text(h.title)
                                    .font(.system(size: 14, weight: .semibold))
                                    .foregroundStyle(p.title)
                            }
                        }
                    }
                }
            }
            .navigationTitle(NSLocalizedString("me_history_title", comment: ""))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(NSLocalizedString("action_done", comment: "")) { showHistorySheet = false }
                }
            }
        }
    }

    private func bookmarksSheet(palette p: ArkPalette) -> some View {
        let uids = Array(store.bookmarkedUids).sorted()
        return NavigationStack {
            List {
                if uids.isEmpty {
                    Text(NSLocalizedString("me_bookmarks_empty", comment: ""))
                        .foregroundStyle(p.muted)
                } else {
                    ForEach(uids, id: \.self) { uid in
                        let match = store.board.feedItems.first(where: { $0.uid == uid })
                        Button {
                            showBookmarksSheet = false
                            detailUidTarget = uid
                        } label: {
                            VStack(alignment: .leading, spacing: 3) {
                                Text(uid)
                                    .font(.system(size: 12, weight: .bold))
                                    .foregroundStyle(p.blue)
                                if let title = match?.title {
                                    Text(title)
                                        .font(.system(size: 14, weight: .semibold))
                                        .foregroundStyle(p.title)
                                }
                            }
                        }
                    }
                }
            }
            .navigationTitle(NSLocalizedString("me_bookmarks_title", comment: ""))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(NSLocalizedString("action_done", comment: "")) { showBookmarksSheet = false }
                }
            }
        }
    }

    private func queueJobsSheet(palette p: ArkPalette) -> some View {
        NavigationStack {
            List {
                if store.queueJobs.isEmpty {
                    Text(NSLocalizedString("me_queue_empty", comment: ""))
                        .foregroundStyle(p.muted)
                } else {
                    ForEach(store.queueJobs) { job in
                        VStack(alignment: .leading, spacing: 4) {
                            HStack {
                                Text(job.title)
                                    .font(.system(size: 14, weight: .semibold))
                                    .foregroundStyle(p.title)
                                Spacer()
                                ArkStatusChip(job.status, foreground: p.blue, background: p.blueSoft, fontSize: 11)
                            }
                            if !job.host.isEmpty {
                                Text(job.host)
                                    .font(.system(size: 12))
                                    .foregroundStyle(p.muted)
                            }
                        }
                    }
                }
            }
            .navigationTitle(NSLocalizedString("me_queue_title", comment: ""))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(NSLocalizedString("action_done", comment: "")) { showQueueSheet = false }
                }
            }
        }
    }

    private func appearanceLabel(_ mode: AppearanceMode) -> String {
        switch mode {
        case .system: return NSLocalizedString("language_follow_system", comment: "")
        case .light: return NSLocalizedString("prefs_light", comment: "")
        case .dark: return NSLocalizedString("prefs_dark", comment: "")
        }
    }

    private func fontSizeLabel(_ preset: FontSizePreset) -> String {
        switch preset {
        case .compact: return NSLocalizedString("font_size_compact", comment: "")
        case .small: return NSLocalizedString("font_size_small", comment: "")
        case .normal: return NSLocalizedString("font_size_normal", comment: "")
        case .large: return NSLocalizedString("font_size_large", comment: "")
        }
    }
}

// MARK: - Native SwiftUI Token Curve Chart (1:1 port of TokenCurveView.java)

public struct TokenCurveChartView: View {
    public let series: TokenCurveScale.WindowSeries?
    public let curvePrefs: TokenCurveScale.CurvePrefs
    @Binding public var activeScope: String

    @Environment(\.colorScheme) private var scheme

    private static let seriesColors: [UInt32] = [
        0xFF2563EB, 0xFF0F766E, 0xFF7C3AED, 0xFFEA580C,
        0xFF0284C7, 0xFF16A34A, 0xFFDB2777, 0xFFCA8A04,
        0xFF4F46E5, 0xFF059669, 0xFF9333EA, 0xFFDC2626
    ]

    public static func color(at index: Int) -> Color {
        Color(argb: seriesColors[abs(index) % seriesColors.count])
    }

    public init(
        series: TokenCurveScale.WindowSeries?,
        curvePrefs: TokenCurveScale.CurvePrefs,
        activeScope: Binding<String>
    ) {
        self.series = series
        self.curvePrefs = curvePrefs
        self._activeScope = activeScope
    }

    private var axisTimeLabels: (String, String, String) {
        let now = NSLocalizedString("roadmap_now_axis", comment: "")
        switch activeScope {
        case "24h": return ("-24h", "-12h", now)
        case "3d":  return ("-3d", "-36h", now)
        case "7d":  return ("-7d", "-3.5d", now)
        default:    return ("-6h", "-3h", now)
        }
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        VStack(alignment: .leading, spacing: 8) {
            if let series, series.bucketCount >= 2 {
                let topLines = Array(series.lines.prefix(curvePrefs.maxLines))
                let smoothedTotal = TokenCurveScale.smoothBuckets(series.totalBuckets, smoothing: curvePrefs.smoothing)
                let smoothedLines = topLines.map { ($0, TokenCurveScale.smoothBuckets($0.buckets, smoothing: curvePrefs.smoothing)) }
                let rawMax: Double = {
                    var m = 0.0
                    if curvePrefs.showTotal && topLines.count > 1 {
                        m = max(m, smoothedTotal.max() ?? 0.0)
                    }
                    for (_, vals) in smoothedLines {
                        m = max(m, vals.max() ?? 0.0)
                    }
                    return m
                }()
                let scaleMax = TokenCurveScale.niceScaleMax(rawMax)
                let (tStart, tMid, tEnd) = axisTimeLabels

                ZStack(alignment: .topTrailing) {
                    Canvas { ctx, size in
                        let leftPad: CGFloat = 38
                        let rightPad: CGFloat = 10
                        let topPad: CGFloat = 12
                        let bottomPad: CGFloat = 20
                        let plotW = max(1, size.width - leftPad - rightPad)
                        let plotH = max(1, size.height - topPad - bottomPad)

                        // Horizontal dashed reference gridlines (0%, 50%, 100%)
                        for frac in [0.0, 0.5, 1.0] {
                            let y = topPad + plotH * CGFloat(1.0 - frac)
                            var grid = Path()
                            grid.move(to: CGPoint(x: leftPad, y: y))
                            grid.addLine(to: CGPoint(x: leftPad + plotW, y: y))
                            ctx.stroke(
                                grid,
                                with: .color(p.border.opacity(0.75)),
                                style: StrokeStyle(lineWidth: 0.9, dash: frac == 0 ? [] : [3, 3])
                            )

                            let labelVal = Int64((scaleMax * frac).rounded())
                            let label = Text(TokenCurveScale.formatTokens(labelVal))
                                .font(.system(size: 10.5))
                                .foregroundColor(p.muted)
                            ctx.draw(label, at: CGPoint(x: leftPad - 5, y: y), anchor: .trailing)
                        }

                        // Vertical midpoint dashed rule + bottom time labels
                        let midX = leftPad + plotW * 0.5
                        var vRule = Path()
                        vRule.move(to: CGPoint(x: midX, y: topPad))
                        vRule.addLine(to: CGPoint(x: midX, y: topPad + plotH))
                        ctx.stroke(vRule, with: .color(p.border.opacity(0.65)), style: StrokeStyle(lineWidth: 0.9, dash: [3, 3]))

                        let axisY = topPad + plotH + 11
                        ctx.draw(Text(tStart).font(.system(size: 10.5)).foregroundColor(p.muted), at: CGPoint(x: leftPad + 2, y: axisY), anchor: .leading)
                        ctx.draw(Text(tMid).font(.system(size: 10.5)).foregroundColor(p.muted), at: CGPoint(x: midX, y: axisY), anchor: .center)
                        ctx.draw(Text(tEnd).font(.system(size: 10.5)).foregroundColor(p.muted), at: CGPoint(x: leftPad + plotW, y: axisY), anchor: .trailing)

                        // Total dashed line when multiple sessions
                        if curvePrefs.showTotal && topLines.count > 1 && smoothedTotal.count >= 2 {
                            let pts = curvePoints(smoothedTotal, scaleMax: scaleMax, left: leftPad, top: topPad, width: plotW, height: plotH)
                            let path = makeCurvePath(points: pts, monotone: curvePrefs.curveStyle == .monotone)
                            ctx.stroke(
                                path,
                                with: .color(p.muted.opacity(0.65)),
                                style: StrokeStyle(lineWidth: 1.5, lineCap: .round, dash: [4, 4])
                            )
                        }

                        // Individual session curves + white-outlined data point dots (matches TokenCurveView.java)
                        for (idx, (_, vals)) in smoothedLines.enumerated() {
                            let pts = curvePoints(vals, scaleMax: scaleMax, left: leftPad, top: topPad, width: plotW, height: plotH)
                            let path = makeCurvePath(points: pts, monotone: curvePrefs.curveStyle == .monotone)
                            let col = Self.color(at: idx)
                            ctx.stroke(path, with: .color(col), style: StrokeStyle(lineWidth: 2.0, lineCap: .round, lineJoin: .round))

                            // Draw crisp white-bordered dots on vertices
                            let strideStep = max(1, pts.count / 12)
                            for (pi, pt) in pts.enumerated() where pi % strideStep == 0 || pi == pts.count - 1 {
                                let dotRect = CGRect(x: pt.x - 3.0, y: pt.y - 3.0, width: 6.0, height: 6.0)
                                ctx.fill(Path(ellipseIn: dotRect), with: .color(col))
                                ctx.stroke(Path(ellipseIn: dotRect), with: .color(p.surface), lineWidth: 1.3)
                            }
                        }
                    }
                    .frame(height: 152)

                    // Floating top-right time-window pill INSIDE chart (`6h ••••`, tap to cycle)
                    Button {
                        activeScope = TokenCurveScale.nextScope(after: activeScope)
                    } label: {
                        HStack(spacing: 5) {
                            Text(activeScope)
                                .font(.system(size: 11.5, weight: .semibold))
                                .foregroundStyle(p.title)
                            HStack(spacing: 3) {
                                ForEach(TokenCurveScale.mobileScopes, id: \.self) { sc in
                                    Circle()
                                        .fill(sc == activeScope ? p.brandBlue : p.muted.opacity(0.35))
                                        .frame(width: 4.5, height: 4.5)
                                }
                            }
                        }
                        .padding(.horizontal, 8)
                        .padding(.vertical, 4)
                        .background(p.surface.opacity(0.92))
                        .clipShape(Capsule())
                        .overlay(Capsule().stroke(p.hairline, lineWidth: 0.8))
                    }
                    .buttonStyle(.plain)
                    .padding(8)
                }
                .padding(.vertical, 6)
                .padding(.horizontal, 6)
                .background(p.nestedReplyBg)
                .clipShape(RoundedRectangle(cornerRadius: 12))
                .overlay(RoundedRectangle(cornerRadius: 12).stroke(p.hairline, lineWidth: 0.8))

                // 2-column compact legend chips directly below chart (matching Android HomeMonitorDeck)
                if !topLines.isEmpty {
                    let cols = [GridItem(.flexible(), spacing: 6), GridItem(.flexible(), spacing: 6)]
                    LazyVGrid(columns: cols, spacing: 6) {
                        ForEach(Array(topLines.prefix(4).enumerated()), id: \.element.id) { idx, line in
                            HStack(spacing: 5) {
                                Circle()
                                    .fill(Self.color(at: idx))
                                    .frame(width: 7, height: 7)
                                Text(line.label)
                                    .font(.system(size: 12, weight: .medium))
                                    .foregroundStyle(p.title)
                                    .lineLimit(1)
                                    .truncationMode(.tail)
                                Spacer(minLength: 4)
                                Text(TokenCurveScale.formatTokens(line.total))
                                    .font(.system(size: 12, weight: .medium))
                                    .foregroundStyle(p.muted)
                                    .fixedSize(horizontal: true, vertical: false)
                            }
                            .padding(.horizontal, 9)
                            .padding(.vertical, 6)
                            .background(p.nestedReplyBg)
                            .clipShape(RoundedRectangle(cornerRadius: 8))
                        }
                    }
                }
            } else {
                Text(NSLocalizedString("token_curve_empty", comment: ""))
                    .font(.system(size: 12.5))
                    .foregroundStyle(p.muted)
                    .frame(maxWidth: .infinity, minHeight: 72)
                    .background(p.nestedReplyBg)
                    .clipShape(RoundedRectangle(cornerRadius: 10))
            }
        }
    }

    private func curvePoints(
        _ values: [Double],
        scaleMax: Double,
        left: CGFloat,
        top: CGFloat,
        width: CGFloat,
        height: CGFloat
    ) -> [CGPoint] {
        guard values.count >= 2 else { return [] }
        let stepX = width / CGFloat(values.count - 1)
        return values.enumerated().map { idx, val in
            let normY = TokenCurveScale.transformY(val, scaleMax: scaleMax, yScale: curvePrefs.yScale)
            let x = left + CGFloat(idx) * stepX
            let y = top + height * CGFloat(1.0 - normY)
            return CGPoint(x: x, y: y)
        }
    }

    /// Fritsch–Carlson monotone cubic interpolation (exact parity with Android `TokenCurveView.java`) or straight polyline.
    private func makeCurvePath(points: [CGPoint], monotone: Bool) -> Path {
        var path = Path()
        guard points.count >= 2 else { return path }
        path.move(to: points[0])
        if !monotone || points.count == 2 {
            for pt in points.dropFirst() {
                path.addLine(to: pt)
            }
            return path
        }

        let n = points.count
        var slopes = [CGFloat](repeating: 0, count: n - 1)
        for i in 0..<(n - 1) {
            let dx = max(0.001, points[i + 1].x - points[i].x)
            slopes[i] = (points[i + 1].y - points[i].y) / dx
        }
        var tangents = [CGFloat](repeating: 0, count: n)
        tangents[0] = slopes[0]
        tangents[n - 1] = slopes[n - 2]
        for i in 1..<(n - 1) {
            if slopes[i - 1] * slopes[i] <= 0 {
                tangents[i] = 0
            } else {
                tangents[i] = (slopes[i - 1] + slopes[i]) * 0.5
            }
        }
        for i in 0..<(n - 1) {
            let dx = (points[i + 1].x - points[i].x) / 3.0
            let c1 = CGPoint(x: points[i].x + dx, y: points[i].y + tangents[i] * dx)
            let c2 = CGPoint(x: points[i + 1].x - dx, y: points[i + 1].y - tangents[i + 1] * dx)
            path.addCurve(to: points[i + 1], control1: c1, control2: c2)
        }
        return path
    }
}
