// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
import ArkCore

/// Native Messages & Agent Sessions hub aligned 1:1 with Android `SimpleMessagesPage.java`:
/// - Top bar: `☰` Quick Menu, title, Project scope picker, Mark-All-Read broom, Refresh.
/// - 4 Quick Category tiles: 回复 (Replies), 提及 (Mentions), 等待确认 (Waiting), ARK 助手 (Assistant).
/// - Live Agent Session list with status indicators, project chips, task refs, and full transcript view.
public struct MessagesTabView: View {
    @ObservedObject var store: WorkspaceStore
    @ObservedObject var prefs: ArkAppPreferences
    public let onOpenMenu: () -> Void
    public let onOpenWeb: () -> Void

    @Environment(\.colorScheme) private var scheme

    @State private var activeCategory: MessageCategory?
    @State private var showAssistant = false
    @State private var selectedSession: AgentSessionItem?

    public enum MessageCategory: String, Identifiable, Sendable {
        case reply
        case mention
        case waiting

        public var id: String { rawValue }
    }

    public init(
        store: WorkspaceStore,
        prefs: ArkAppPreferences,
        onOpenMenu: @escaping () -> Void,
        onOpenWeb: @escaping () -> Void
    ) {
        self.store = store
        self.prefs = prefs
        self.onOpenMenu = onOpenMenu
        self.onOpenWeb = onOpenWeb
    }

    private var scopedNotices: [MessageNoticeItem] {
        guard !store.selectedProjectId.isEmpty else { return store.notices }
        return store.notices.filter { $0.projectId.isEmpty || $0.projectId == store.selectedProjectId }
    }

    private var scopedSessions: [AgentSessionItem] {
        guard !store.selectedProjectId.isEmpty else { return store.sessions }
        return store.sessions.filter { $0.projectId.isEmpty || $0.projectId == store.selectedProjectId }
    }

    private var replyUnreadCount: Int {
        max(scopedNotices.filter { $0.category == "reply" && $0.unread }.count, store.board.unreadReplyCount)
    }

    private var mentionUnreadCount: Int {
        max(scopedNotices.filter { $0.category == "mention" && $0.unread }.count, store.board.unreadMentionCount)
    }

    private var waitingUnreadCount: Int {
        max(scopedNotices.filter { $0.category == "waiting" && $0.unread }.count, store.board.unreadWaitingCount)
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        VStack(spacing: 0) {
            // 1. Top Chrome Bar matching Android SimpleMessagesPage: [☰] 消息     [↻] [Broom] [Inbox]
            HStack(spacing: 10) {
                Button(action: onOpenMenu) {
                    Image(systemName: "line.3.horizontal")
                        .font(.system(size: 18, weight: .semibold))
                        .foregroundStyle(p.title)
                        .frame(width: 34, height: 34)
                }
                .buttonStyle(.plain)

                Text(NSLocalizedString("nav_messages", comment: ""))
                    .font(.system(size: 19, weight: .bold))
                    .foregroundStyle(p.title)

                Spacer()

                Button {
                    Task { await store.refreshMessages() }
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 16.5, weight: .regular))
                        .foregroundStyle(p.muted)
                        .frame(width: 34, height: 34)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(NSLocalizedString("action_refresh", comment: ""))

                Button {
                    Task { await store.markAllNoticesRead() }
                } label: {
                    Image(systemName: "sparkles")
                        .font(.system(size: 16, weight: .regular))
                        .foregroundStyle(p.muted)
                        .frame(width: 34, height: 34)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(NSLocalizedString("simple_msg_mark_all_read", comment: ""))

                Button(action: onOpenWeb) {
                    Image(systemName: "tray")
                        .font(.system(size: 16.5, weight: .regular))
                        .foregroundStyle(p.muted)
                        .frame(width: 34, height: 34)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(NSLocalizedString("open_in_web", comment: ""))
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 8)
            .background(p.chrome)

            ArkHairline()

            ScrollView {
                LazyVStack(spacing: 8) {
                    // 2. Full-width flat 4-Category Monochrome Entry Strip (matches t0907_01_messages_initial.png)
                    quickCategoryBar(palette: p)

                    // 3. Full-width flat Agent Sessions Section
                    sessionsSection(palette: p)
                }
                .padding(.bottom, 16)
            }
            .refreshable {
                await store.refreshMessages()
            }
        }
        .background(p.canvas)
        .sheet(item: $activeCategory) { cat in
            NavigationStack {
                MessageCategoryView(
                    store: store,
                    prefs: prefs,
                    category: cat,
                    notices: scopedNotices.filter { $0.category == cat.rawValue },
                    onOpenWeb: onOpenWeb
                )
            }
        }
        .sheet(isPresented: $showAssistant) {
            NavigationStack {
                AssistantChatView(store: store)
            }
        }
        .sheet(item: $selectedSession) { session in
            NavigationStack {
                AgentSessionView(store: store, sessionItem: session)
            }
        }
    }

    private func projectScopeMenu(palette p: ArkPalette) -> some View {
        let label = store.selectedProjectId.isEmpty
            ? NSLocalizedString("all_projects", comment: "")
            : "#\(store.effectiveProjectName)"
        return Menu {
            Button(NSLocalizedString("all_projects", comment: "")) {
                store.selectedProjectId = ""
                Task { await store.refreshMessages() }
            }
            ForEach(store.board.projects) { proj in
                Button("#\(proj.name)") {
                    store.selectedProjectId = proj.id
                    Task { await store.refreshMessages() }
                }
            }
        } label: {
            HStack(spacing: 4) {
                Text(label)
                    .font(.system(size: 13, weight: .medium))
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
    }

    private func quickCategoryBar(palette p: ArkPalette) -> some View {
        HStack(spacing: 4) {
            categoryTile(
                title: NSLocalizedString("simple_msg_replies", comment: ""),
                icon: "bubble.left",
                badge: replyUnreadCount,
                palette: p
            ) {
                activeCategory = .reply
            }

            categoryTile(
                title: NSLocalizedString("simple_msg_mentions", comment: ""),
                icon: "at",
                badge: mentionUnreadCount,
                palette: p
            ) {
                activeCategory = .mention
            }

            categoryTile(
                title: NSLocalizedString("simple_msg_waiting", comment: ""),
                icon: "questionmark.bubble",
                badge: waitingUnreadCount,
                palette: p
            ) {
                activeCategory = .waiting
            }

            categoryTile(
                title: NSLocalizedString("simple_msg_assistant", comment: ""),
                icon: "lightbulb",
                badge: 0,
                palette: p
            ) {
                showAssistant = true
            }
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 16)
        .background(p.surface)
    }

    private func categoryTile(
        title: String,
        icon: String,
        badge: Int,
        palette p: ArkPalette,
        action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            VStack(spacing: 8) {
                ZStack(alignment: .topTrailing) {
                    Image(systemName: icon)
                        .font(.system(size: 22, weight: .regular))
                        .foregroundStyle(p.title)
                        .frame(width: 34, height: 30)
                    if badge > 0 {
                        ArkUnreadBadge(count: badge)
                            .offset(x: 9, y: -6)
                    }
                }
                Text(title)
                    .font(.system(size: 13, weight: .regular))
                    .foregroundStyle(p.title)
                    .lineLimit(1)
            }
            .frame(maxWidth: .infinity)
        }
        .buttonStyle(.plain)
    }

    private func sessionsSection(palette p: ArkPalette) -> some View {
        let activeCount = scopedSessions.filter(\.isRunning).count
        return VStack(alignment: .leading, spacing: 0) {
            // Controls row: [所有工程 ▾]         [+ 新建] [历史]
            VStack(alignment: .leading, spacing: 8) {
                HStack(spacing: 8) {
                    projectScopeMenu(palette: p)

                    Spacer()

                    Button {
                        showAssistant = true
                    } label: {
                        Text(NSLocalizedString("simple_msg_new", comment: ""))
                            .font(.system(size: 13, weight: .semibold))
                            .foregroundStyle(p.blue)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 6)
                            .background(p.blueSoft)
                            .clipShape(Capsule())
                    }
                    .buttonStyle(.plain)

                    Button {
                        activeCategory = .reply
                    } label: {
                        Text(NSLocalizedString("simple_msg_history", comment: ""))
                            .font(.system(size: 13, weight: .medium))
                            .foregroundStyle(p.muted)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 6)
                            .background(p.pillBg)
                            .clipShape(Capsule())
                    }
                    .buttonStyle(.plain)
                }

                HStack {
                    Text(String(format: NSLocalizedString("simple_msg_sessions_header", comment: ""), activeCount, scopedSessions.count))
                        .font(.system(size: 13))
                        .foregroundStyle(p.muted)
                    Spacer()
                    if store.isLoadingMessages {
                        ProgressView()
                            .scaleEffect(0.75)
                    }
                }
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 11)

            ArkHairline()

            if scopedSessions.isEmpty {
                VStack(spacing: 8) {
                    Image(systemName: "bubble.left.and.bubble.right")
                        .font(.system(size: 26))
                        .foregroundStyle(p.muted)
                    Text(NSLocalizedString("simple_msg_no_sessions", comment: ""))
                        .font(.system(size: 13.5))
                        .foregroundStyle(p.muted)
                }
                .frame(maxWidth: .infinity)
                .padding(.vertical, 32)
            } else {
                ForEach(Array(scopedSessions.enumerated()), id: \.element.id) { idx, session in
                    Button {
                        selectedSession = session
                    } label: {
                        sessionRow(session, palette: p)
                    }
                    .buttonStyle(.plain)

                    if idx < scopedSessions.count - 1 {
                        ArkHairline()
                    }
                }
            }
        }
        .background(p.surface)
    }

    private func localizedSessionStatus(_ s: AgentSessionItem, palette p: ArkPalette) -> (String, Color) {
        if s.isRunning {
            return (NSLocalizedString("status_running", comment: ""), p.roleBase(.running))
        }
        let st = s.status.lowercased()
        if st.contains("wait") || st.contains("pause") {
            return (NSLocalizedString("status_waiting", comment: ""), p.roleBase(.warn))
        }
        if st.contains("err") || st.contains("fail") {
            return (s.status, p.roleBase(.error))
        }
        return (NSLocalizedString("status_idle", comment: ""), p.muted)
    }

    /// Flat avatar-less Android session row matching `t0907_01_messages_initial.png`:
    /// Line 1: Bold title + relative time
    /// Line 2: Colored dot + localized status · #Project · Platform/Task
    private func sessionRow(_ s: AgentSessionItem, palette p: ArkPalette) -> some View {
        let (statusLabel, statusColor) = localizedSessionStatus(s, palette: p)
        var metaParts: [String] = []
        if !s.projectName.isEmpty { metaParts.append("#\(s.projectName)") }
        if !s.platform.isEmpty { metaParts.append(s.platform) }
        if !s.taskRef.isEmpty { metaParts.append(s.taskRef) }

        return VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text(s.title)
                    .font(.system(size: 17, weight: .bold))
                    .foregroundStyle(p.title)
                    .lineLimit(1)
                Spacer(minLength: 8)
                if !s.lastActivityAt.isEmpty {
                    Text(ArkTimeFormat.relative(s.lastActivityAt))
                        .font(.system(size: 13))
                        .foregroundStyle(p.muted)
                }
            }

            HStack(spacing: 6) {
                Circle()
                    .fill(statusColor)
                    .frame(width: 7, height: 7)
                Text(statusLabel)
                    .font(.system(size: 13.5, weight: .medium))
                    .foregroundStyle(statusColor)
                if !metaParts.isEmpty {
                    Text("· \(metaParts.joined(separator: " · "))")
                        .font(.system(size: 13.5))
                        .foregroundStyle(p.muted)
                        .lineLimit(1)
                        .truncationMode(.tail)
                }
                Spacer(minLength: 0)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 13)
        .contentShape(Rectangle())
    }
}

// MARK: - Message Category Drill-Down

public struct MessageCategoryView: View {
    @ObservedObject var store: WorkspaceStore
    @ObservedObject var prefs: ArkAppPreferences
    public let category: MessagesTabView.MessageCategory
    public let notices: [MessageNoticeItem]
    public let onOpenWeb: () -> Void

    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @State private var selectedNotice: MessageNoticeItem?

    private var titleText: String {
        switch category {
        case .reply: return NSLocalizedString("simple_msg_replies", comment: "")
        case .mention: return NSLocalizedString("simple_msg_mentions", comment: "")
        case .waiting: return NSLocalizedString("simple_msg_waiting", comment: "")
        }
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        Group {
            if notices.isEmpty {
                VStack(spacing: 10) {
                    Image(systemName: "tray")
                        .font(.system(size: 28))
                        .foregroundStyle(p.muted)
                    Text(NSLocalizedString("simple_msg_category_empty", comment: ""))
                        .font(.system(size: 14))
                        .foregroundStyle(p.muted)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    LazyVStack(spacing: 8) {
                        ForEach(notices) { item in
                            Button {
                                if !item.uid.isEmpty {
                                    selectedNotice = item
                                }
                            } label: {
                                VStack(alignment: .leading, spacing: 6) {
                                    HStack(spacing: 6) {
                                        if !item.uid.isEmpty {
                                            ArkStatusChip(item.uid, foreground: p.blue, background: p.blueSoft, fontSize: 11)
                                        }
                                        Text(item.author)
                                            .font(.system(size: 12.5, weight: .semibold))
                                            .foregroundStyle(p.title)
                                        Spacer()
                                        if !item.at.isEmpty {
                                            Text(ArkTimeFormat.relative(item.at))
                                                .font(.system(size: 11.5))
                                                .foregroundStyle(p.muted)
                                        }
                                    }
                                    if !item.title.isEmpty {
                                        Text(item.title)
                                            .font(.system(size: 14, weight: .semibold))
                                            .foregroundStyle(p.title)
                                    }
                                    if !item.body.isEmpty {
                                        Text(item.body)
                                            .font(.system(size: 13))
                                            .foregroundStyle(p.body)
                                            .lineLimit(4)
                                    }
                                }
                                .padding(12)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .background(item.unread ? p.roleBg(.unread) : p.surface)
                                .clipShape(RoundedRectangle(cornerRadius: 12))
                                .overlay(RoundedRectangle(cornerRadius: 12).stroke(p.hairline, lineWidth: 1))
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    .padding(12)
                }
            }
        }
        .background(p.canvas.ignoresSafeArea())
        .navigationTitle(titleText)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                Button(NSLocalizedString("action_done", comment: "")) { dismiss() }
            }
        }
        .fullScreenCover(item: $selectedNotice) { item in
            NavigationStack {
                UnitDetailView(
                    store: store,
                    prefs: prefs,
                    uid: item.uid,
                    projectId: item.projectId,
                    titleHint: item.title,
                    onOpenWeb: onOpenWeb
                )
            }
        }
    }
}

// MARK: - Live Agent Session Conversation

public struct AgentSessionView: View {
    @ObservedObject var store: WorkspaceStore
    public let sessionItem: AgentSessionItem

    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme

    @State private var messages: [SessionTranscriptItem] = []
    @State private var isLoading = true
    @State private var draft = ""
    @State private var isSending = false

    public init(store: WorkspaceStore, sessionItem: AgentSessionItem) {
        self.store = store
        self.sessionItem = sessionItem
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        VStack(spacing: 0) {
            if isLoading && messages.isEmpty {
                ProgressView()
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if messages.isEmpty {
                Text(NSLocalizedString("simple_msg_no_transcript", comment: ""))
                    .font(.system(size: 14))
                    .foregroundStyle(p.muted)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 10) {
                        ForEach(messages) { msg in
                            let isUser = msg.role.lowercased() == "user" || msg.role.lowercased() == "human"
                            HStack {
                                if isUser { Spacer(minLength: 40) }
                                VStack(alignment: .leading, spacing: 4) {
                                    HStack(spacing: 6) {
                                        Text(msg.role)
                                            .font(.system(size: 11, weight: .semibold))
                                            .foregroundStyle(isUser ? .white.opacity(0.85) : p.muted)
                                        if !msg.at.isEmpty {
                                            Text(ArkTimeFormat.relative(msg.at))
                                                .font(.system(size: 10.5))
                                                .foregroundStyle(isUser ? .white.opacity(0.7) : p.muted)
                                        }
                                    }
                                    if isUser {
                                        Text(msg.body)
                                            .font(.system(size: 14))
                                            .foregroundStyle(.white)
                                    } else {
                                        ArkMarkdownView(msg.body)
                                    }
                                }
                                .padding(12)
                                .background(isUser ? p.brandBlue : p.surface)
                                .clipShape(RoundedRectangle(cornerRadius: 12))
                                .overlay(
                                    RoundedRectangle(cornerRadius: 12)
                                        .stroke(isUser ? Color.clear : p.hairline, lineWidth: 1)
                                )
                                if !isUser { Spacer(minLength: 32) }
                            }
                        }
                    }
                    .padding(12)
                }
                .refreshable {
                    await loadTranscript()
                }
            }

            if !store.session.isReadOnly {
                ArkHairline()
                HStack(spacing: 8) {
                    TextField(NSLocalizedString("simple_msg_input_placeholder", comment: ""), text: $draft, axis: .vertical)
                        .lineLimit(1...4)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 8)
                        .background(p.pillBg)
                        .clipShape(RoundedRectangle(cornerRadius: 18))

                    Button {
                        Task { await send() }
                    } label: {
                        Image(systemName: "arrow.up.circle.fill")
                            .font(.system(size: 30))
                            .foregroundStyle(draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? p.muted : p.brandBlue)
                    }
                    .buttonStyle(.plain)
                    .disabled(isSending || draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(p.chrome)
            }
        }
        .background(p.canvas.ignoresSafeArea())
        .navigationTitle(sessionItem.title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                Button(NSLocalizedString("action_done", comment: "")) { dismiss() }
            }
        }
        .task {
            await loadTranscript()
        }
    }

    private func loadTranscript() async {
        isLoading = true
        defer { isLoading = false }
        let pid = sessionItem.projectId.isEmpty ? store.effectiveProjectId : sessionItem.projectId
        if let list = try? await store.client.getAgentSessionTranscript(sessionId: sessionItem.id, projectId: pid) {
            messages = list
        }
    }

    private func send() async {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return }
        isSending = true
        defer { isSending = false }
        let pid = sessionItem.projectId.isEmpty ? store.effectiveProjectId : sessionItem.projectId
        do {
            try await store.client.sendSessionMessage(sessionId: sessionItem.id, projectId: pid, body: text)
            draft = ""
            await loadTranscript()
        } catch {
            store.showToast(error.localizedDescription)
        }
    }
}

// MARK: - ARK Personal Assistant Chat (also invoked from QuickDispatchSheet)

public struct AssistantChatView: View {
    @ObservedObject var store: WorkspaceStore
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme

    @State private var draft = ""
    @State private var isLoading = false
    @State private var isSending = false

    public init(store: WorkspaceStore) {
        self.store = store
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        VStack(spacing: 0) {
            if isLoading && store.assistantMessages.isEmpty {
                ProgressView()
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if store.assistantMessages.isEmpty {
                VStack(spacing: 10) {
                    Image(systemName: "sparkles")
                        .font(.system(size: 32))
                        .foregroundStyle(p.brandBlue)
                    Text(NSLocalizedString("simple_msg_assistant", comment: ""))
                        .font(.system(size: 16, weight: .bold))
                        .foregroundStyle(p.title)
                    Text(NSLocalizedString("assistant_empty_hint", comment: ""))
                        .font(.system(size: 13.5))
                        .foregroundStyle(p.muted)
                        .multilineTextAlignment(.center)
                }
                .padding(24)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 10) {
                        ForEach(store.assistantMessages) { msg in
                            let isUser = msg.role.lowercased() == "user"
                            HStack {
                                if isUser { Spacer(minLength: 40) }
                                VStack(alignment: .leading, spacing: 4) {
                                    if isUser {
                                        Text(msg.text)
                                            .font(.system(size: 14))
                                            .foregroundStyle(.white)
                                    } else {
                                        ArkMarkdownView(msg.text)
                                    }
                                }
                                .padding(12)
                                .background(isUser ? p.brandBlue : p.surface)
                                .clipShape(RoundedRectangle(cornerRadius: 12))
                                .overlay(
                                    RoundedRectangle(cornerRadius: 12)
                                        .stroke(isUser ? Color.clear : p.hairline, lineWidth: 1)
                                )
                                if !isUser { Spacer(minLength: 32) }
                            }
                        }
                    }
                    .padding(12)
                }
            }

            if !store.session.isReadOnly {
                ArkHairline()
                HStack(spacing: 8) {
                    TextField(NSLocalizedString("assistant_input_placeholder", comment: ""), text: $draft, axis: .vertical)
                        .lineLimit(1...4)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 8)
                        .background(p.pillBg)
                        .clipShape(RoundedRectangle(cornerRadius: 18))

                    Button {
                        Task { await send() }
                    } label: {
                        Image(systemName: "arrow.up.circle.fill")
                            .font(.system(size: 30))
                            .foregroundStyle(draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? p.muted : p.brandBlue)
                    }
                    .buttonStyle(.plain)
                    .disabled(isSending || draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(p.chrome)
            }
        }
        .background(p.canvas.ignoresSafeArea())
        .navigationTitle(NSLocalizedString("simple_msg_assistant", comment: ""))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                Button(NSLocalizedString("action_done", comment: "")) { dismiss() }
            }
        }
        .task {
            isLoading = true
            defer { isLoading = false }
            if let list = try? await store.client.getAssistantMessages(projectId: store.effectiveProjectId) {
                store.assistantMessages = list
            }
        }
    }

    private func send() async {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return }
        isSending = true
        defer { isSending = false }
        let userMsg = AssistantChatMessage(id: UUID().uuidString, role: "user", text: text)
        store.assistantMessages.append(userMsg)
        draft = ""
        do {
            if let reply = try await store.client.sendAssistantMessage(projectId: store.effectiveProjectId, text: text) {
                store.assistantMessages.append(reply)
            }
        } catch {
            store.showToast(error.localizedDescription)
        }
    }
}
