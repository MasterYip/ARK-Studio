// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
import ArkCore

/// Primary signed-in native Default Edition workspace frame, 1:1 aligned with Android
/// `ShellActivity.java` + `BaseActivity.buildSimpleWorkspaceFrame`:
/// - Bottom bar: `首页 (Feed)` | `地图 (Map)` | Center 48pt Zhihu-blue `+` Quick Dispatch | `消息 (Messages)` | `我的 (Me)`.
/// - Seamless Experience Mode toggle (`Default` native vs `Web` `WebWorkspaceView`), plus
///   on-demand Web fallback modal for deep desktop/admin pages.
public struct WorkspaceShellView: View {
    public enum Tab: Int, CaseIterable, Sendable {
        case feed = 0
        case map = 1
        case messages = 2
        case me = 3
    }

    @ObservedObject var coordinator: AppCoordinator
    @ObservedObject var prefs: ArkAppPreferences
    public let server: SavedServer
    public let session: AccountSession
    public let deviceId: String
    public let initialTab: Tab
    public let initialRoute: String?

    @StateObject private var store: WorkspaceStore
    @Environment(\.colorScheme) private var scheme

    @State private var selectedTab: Tab
    @State private var showQuickDispatch = false
    @State private var showQuickMenu = false
    @State private var showWebFallback = false
    @State private var showAppSettings = false
    @State private var deepLinkDetail: FeedItem?
    @State private var deepLinkWorkspaceSettings = false
    @State private var deepLinkTokenCurveDialog = false

    public init(
        coordinator: AppCoordinator,
        prefs: ArkAppPreferences,
        server: SavedServer,
        session: AccountSession,
        deviceId: String,
        initialTab: Tab = .feed,
        initialRoute: String? = nil
    ) {
        self.coordinator = coordinator
        self.prefs = prefs
        self.server = server
        self.session = session
        self.deviceId = deviceId
        self.initialTab = initialTab
        self.initialRoute = initialRoute
        self._selectedTab = State(initialValue: initialTab)
        self._store = StateObject(
            wrappedValue: WorkspaceStore(
                server: server,
                session: session,
                deviceId: deviceId,
                onSessionExpired: {
                    coordinator.serverStates[server.id] = .signedOut
                    coordinator.closeWorkspace()
                    coordinator.errorMessage = NSLocalizedString("error_session_expired", comment: "")
                }
            )
        )
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        Group {
            if prefs.experienceMode != .default {
                WebWorkspaceView(
                    server: server,
                    session: session,
                    deviceId: deviceId,
                    onExitToServers: { coordinator.closeWorkspace() },
                    onSessionExpired: {
                        coordinator.serverStates[server.id] = .signedOut
                        coordinator.closeWorkspace()
                        coordinator.errorMessage = NSLocalizedString("error_session_expired", comment: "")
                    },
                    onRelinkRequested: { coordinator.relinkPromptServer = server },
                    onIdentityPinned: { coordinator.updatePinnedIdentity(for: server, identity: $0) }
                )
            } else {
                ZStack(alignment: .bottom) {
                    VStack(spacing: 0) {
                        // Active tab content stage
                        ZStack {
                            switch selectedTab {
                            case .feed:
                                FeedTabView(
                                    store: store,
                                    prefs: prefs,
                                    onOpenMenu: { showQuickMenu = true },
                                    onOpenWeb: { showWebFallback = true }
                                )
                            case .map:
                                MapTabView(
                                    store: store,
                                    prefs: prefs,
                                    initialMode: initialRoute == "map_graph" ? .graph : (initialRoute == "map_timeline" ? .timeline : .roadmap),
                                    onOpenMenu: { showQuickMenu = true },
                                    onOpenWeb: { showWebFallback = true }
                                )
                            case .messages:
                                MessagesTabView(
                                    store: store,
                                    prefs: prefs,
                                    onOpenMenu: { showQuickMenu = true },
                                    onOpenWeb: { showWebFallback = true }
                                )
                            case .me:
                                MeTabView(
                                    coordinator: coordinator,
                                    store: store,
                                    prefs: prefs,
                                    onOpenMenu: { showQuickMenu = true },
                                    onOpenWeb: { showWebFallback = true },
                                    onOpenAppSettings: { showAppSettings = true },
                                    openWorkspaceSettingsInitially: deepLinkWorkspaceSettings,
                                    openTokenCurveDialogInitially: deepLinkTokenCurveDialog
                                )
                            }
                        }
                        .frame(maxWidth: .infinity, maxHeight: .infinity)

                        ArkHairline()

                        // Native 4-Tab + Center Blue '+' Bottom Bar (exact parity with MobileWorkspaceBar.simpleBar)
                        bottomNavigationBar(palette: p)
                    }

                    if let toast = store.toastMessage {
                        Text(toast)
                            .font(.system(size: 13.5, weight: .medium))
                            .foregroundStyle(.white)
                            .padding(.horizontal, 16)
                            .padding(.vertical, 10)
                            .background(Color(argb: 0xFF1E293B))
                            .clipShape(Capsule())
                            .shadow(color: .black.opacity(0.2), radius: 8, y: 3)
                            .padding(.bottom, 74)
                            .transition(.move(edge: .bottom).combined(with: .opacity))
                    }
                }
                .background(p.canvas.ignoresSafeArea())
            }
        }
        .task {
            await store.refreshAll(prefs: prefs, fresh: true)
            applyInitialRouteIfNeeded()
        }
        .sheet(isPresented: $showQuickDispatch) {
            QuickDispatchSheet(store: store, prefs: prefs)
        }
        .sheet(isPresented: $showQuickMenu) {
            quickMenuSheet(palette: p)
        }
        .fullScreenCover(isPresented: $showWebFallback) {
            WebWorkspaceView(
                server: server,
                session: session,
                deviceId: deviceId,
                onExitToServers: { showWebFallback = false },
                onSessionExpired: {
                    showWebFallback = false
                    coordinator.serverStates[server.id] = .signedOut
                    coordinator.closeWorkspace()
                },
                onRelinkRequested: {
                    showWebFallback = false
                    coordinator.relinkPromptServer = server
                },
                onIdentityPinned: { coordinator.updatePinnedIdentity(for: server, identity: $0) }
            )
        }
        .fullScreenCover(isPresented: $showAppSettings) {
            AppSettingsView(coordinator: coordinator, prefs: prefs)
        }
        .fullScreenCover(item: $deepLinkDetail) { item in
            NavigationStack {
                UnitDetailView(
                    store: store,
                    prefs: prefs,
                    feedItem: item,
                    onOpenWeb: { showWebFallback = true }
                )
            }
        }
    }

    private func applyInitialRouteIfNeeded() {
        guard let route = initialRoute, !route.isEmpty else { return }
        switch route {
        case "feed":
            prefs.feedLayout = .zhihu
            selectedTab = .feed
        case "quick_dispatch":
            prefs.feedLayout = .zhihu
            showQuickDispatch = true
        case "waterfall":
            prefs.feedLayout = .waterfall
            selectedTab = .feed
        case "detail_acceptance":
            if let item = store.board.feedItems.first(where: { $0.kind == "acceptance" }) {
                deepLinkDetail = item
            }
        case "detail_approval":
            if let item = store.board.feedItems.first(where: { $0.kind == "approval" }) {
                deepLinkDetail = item
            }
        case "map_roadmap":
            selectedTab = .map
        case "messages":
            selectedTab = .messages
        case "me":
            selectedTab = .me
        case "workspace_settings":
            deepLinkWorkspaceSettings = true
            selectedTab = .me
        case "token_curve_dialog":
            deepLinkWorkspaceSettings = true
            deepLinkTokenCurveDialog = true
            selectedTab = .me
        default:
            break
        }
    }

    // MARK: - Bottom Bar (4 Tabs + Center Floating Blue '+' Button)

    private func bottomNavigationBar(palette p: ArkPalette) -> some View {
        HStack(spacing: 0) {
            tabButton(
                tab: .feed,
                title: NSLocalizedString("nav_home", comment: ""),
                icon: selectedTab == .feed ? "house.fill" : "house",
                badge: store.totalFeedUnread,
                palette: p
            )

            tabButton(
                tab: .map,
                title: NSLocalizedString("nav_map", comment: ""),
                icon: selectedTab == .map ? "map.fill" : "map",
                badge: 0,
                palette: p
            )

            // Center floating Zhihu-blue '+' Quick Dispatch FAB
            Button {
                showQuickDispatch = true
            } label: {
                ZStack {
                    Circle()
                        .fill(p.brandBlue)
                        .frame(width: 44, height: 44)
                        .shadow(color: p.brandBlue.opacity(0.32), radius: 6, y: 2)
                    Image(systemName: "plus")
                        .font(.system(size: 20, weight: .semibold))
                        .foregroundStyle(.white)
                }
                .frame(maxWidth: .infinity)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(NSLocalizedString("quick_dispatch_title", comment: ""))

            tabButton(
                tab: .messages,
                title: NSLocalizedString("nav_messages", comment: ""),
                icon: selectedTab == .messages ? "bubble.left.fill" : "bubble.left",
                badge: store.totalMessagesUnread,
                palette: p
            )

            // Me Tab with user avatar circle (exact parity with Android "DE" circle avatar)
            Button {
                selectedTab = .me
            } label: {
                VStack(spacing: 3) {
                    ZStack {
                        if selectedTab == .me {
                            Capsule()
                                .fill(p.blueSoft)
                                .frame(width: 50, height: 28)
                        }
                        ArkAvatarCircle(name: store.displayUserName, size: 22)
                    }
                    .frame(height: 28)
                    Text(NSLocalizedString("nav_me", comment: ""))
                        .font(.system(size: 10.5, weight: selectedTab == .me ? .semibold : .regular))
                        .foregroundStyle(selectedTab == .me ? p.blue : p.muted)
                }
                .frame(maxWidth: .infinity)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        }
        .padding(.top, 6)
        .padding(.bottom, 4)
        .background(p.chrome)
    }

    private func tabButton(tab: Tab, title: String, icon: String, badge: Int, palette p: ArkPalette) -> some View {
        let active = (selectedTab == tab)
        return Button {
            selectedTab = tab
        } label: {
            VStack(spacing: 3) {
                ZStack(alignment: .topTrailing) {
                    ZStack {
                        if active {
                            Capsule()
                                .fill(p.blueSoft)
                                .frame(width: 50, height: 28)
                        }
                        Image(systemName: icon)
                            .font(.system(size: 18, weight: active ? .semibold : .regular))
                            .foregroundStyle(active ? p.blue : p.muted)
                    }
                    .frame(width: 50, height: 28)

                    if badge > 0 {
                        ArkUnreadBadge(count: badge)
                            .offset(x: 4, y: -4)
                    }
                }
                Text(title)
                    .font(.system(size: 10.5, weight: active ? .semibold : .regular))
                    .foregroundStyle(active ? p.blue : p.muted)
            }
            .frame(maxWidth: .infinity)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    // MARK: - Quick Menu Drawer Sheet (`☰`)

    private func quickMenuSheet(palette p: ArkPalette) -> some View {
        NavigationStack {
            List {
                Section(header: Text(NSLocalizedString("quick_menu_server", comment: ""))) {
                    HStack(spacing: 10) {
                        ArkPrismLogo(size: 28)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(server.name)
                                .font(.system(size: 15, weight: .bold))
                            Text(server.serverUrl)
                                .font(.caption)
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                        }
                    }
                    Button {
                        showQuickMenu = false
                        coordinator.closeWorkspace()
                    } label: {
                        Label(NSLocalizedString("switch_server", comment: ""), systemImage: "server.rack")
                    }
                }

                if !store.board.projects.isEmpty {
                    Section(header: Text(NSLocalizedString("quick_menu_projects", comment: ""))) {
                        Button {
                            store.selectedProjectId = ""
                            showQuickMenu = false
                        } label: {
                            HStack {
                                Text(NSLocalizedString("all_projects", comment: ""))
                                Spacer()
                                if store.selectedProjectId.isEmpty {
                                    Image(systemName: "checkmark").foregroundStyle(p.blue)
                                }
                            }
                        }
                        ForEach(store.board.projects) { proj in
                            Button {
                                store.selectedProjectId = proj.id
                                showQuickMenu = false
                                Task { await store.refreshMap() }
                            } label: {
                                HStack {
                                    Text("#\(proj.name)")
                                    Spacer()
                                    if proj.unreadCount > 0 {
                                        ArkUnreadBadge(count: proj.unreadCount)
                                    }
                                    if store.selectedProjectId == proj.id {
                                        Image(systemName: "checkmark").foregroundStyle(p.blue)
                                    }
                                }
                            }
                        }
                    }
                }

                Section(header: Text(NSLocalizedString("quick_menu_tools", comment: ""))) {
                    Button {
                        showQuickMenu = false
                        showWebFallback = true
                    } label: {
                        Label(NSLocalizedString("open_in_web", comment: ""), systemImage: "globe")
                    }
                    Button {
                        showQuickMenu = false
                        showAppSettings = true
                    } label: {
                        Label(NSLocalizedString("app_settings", comment: ""), systemImage: "gearshape")
                    }
                }
            }
            .navigationTitle(NSLocalizedString("quick_menu_title", comment: ""))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(NSLocalizedString("action_done", comment: "")) {
                        showQuickMenu = false
                    }
                }
            }
        }
        .presentationDetents([.medium, .large])
    }
}
