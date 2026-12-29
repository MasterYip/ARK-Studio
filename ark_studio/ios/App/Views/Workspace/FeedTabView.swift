// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
import ArkCore

/// 1:1 SwiftUI alignment with Android `SimpleFeedPage.java` + `ZhihuReviewCardView.java` +
/// `XiaohongshuCardView.java` + `SimpleSearchActivity.java` (matching `t1060_01_feed_stage_guard.png`):
/// - Top search bar (`☰` menu + rounded blue-bordered search pill with `"搜索"` button).
/// - Sub-tabs (`推荐` + unread count, `热榜`, `验收`, `审批`, `决策`) with blue bottom indicator.
/// - Unread quick ticker row (`未读` + latest unread title + relative time `›`).
/// - Zhihu Reading Feed cards: unread warm-orange background + 3pt left solid orange stripe
///   (NO redundant "新" tag per D-0925), bounded left author row preventing right `P0`/`P1`/`...` clip,
///   cross-stage isolated Auto-Approval redline/status box (T-1060), review_group media strip (T-1043),
///   and inline `△ 批准/验收/决策` | `▽ 退回` | `○ 回复` | `☆ 收藏` | relative time row.
/// - Xiaohongshu 2-column Waterfall grid toggleable from Me -> Feed Layout.
public struct FeedTabView: View {
    public enum SubTab: String, CaseIterable, Identifiable {
        case recommend
        case hot
        case acceptance
        case approval
        case decision

        public var id: String { rawValue }
    }

    @ObservedObject var store: WorkspaceStore
    @ObservedObject var prefs: ArkAppPreferences
    public let onOpenMenu: () -> Void
    public let onOpenWeb: () -> Void

    @Environment(\.colorScheme) private var scheme
    @State private var subTab: SubTab = .recommend
    @State private var selectedDetailItem: FeedItem?
    @State private var sendBackItem: FeedItem?
    @State private var sendBackReason: String = ""
    @State private var showSearch = false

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

    private var projectScopedItems: [FeedItem] {
        guard !store.selectedProjectId.isEmpty else { return store.board.feedItems }
        return store.board.feedItems.filter { $0.projectId.isEmpty || $0.projectId == store.selectedProjectId }
    }

    private var filteredItems: [FeedItem] {
        let base = projectScopedItems
        switch subTab {
        case .recommend:
            return base
        case .hot:
            return base.sorted { a, b in
                if a.commentCount != b.commentCount { return a.commentCount > b.commentCount }
                if a.isCriticalImportance != b.isCriticalImportance { return a.isCriticalImportance }
                return a.updatedAt > b.updatedAt
            }
        case .acceptance:
            return base.filter { $0.kind == "acceptance" }
        case .approval:
            return base.filter { $0.kind == "approval" }
        case .decision:
            return base.filter { $0.kind == "decision" }
        }
    }

    private var latestUnread: FeedItem? {
        filteredItems.first(where: \.unread)
    }

    private func badgeCount(for tab: SubTab) -> Int {
        switch tab {
        case .recommend: return projectScopedItems.filter(\.unread).count
        case .hot: return 0
        case .acceptance: return projectScopedItems.filter { $0.kind == "acceptance" }.count
        case .approval: return projectScopedItems.filter { $0.kind == "approval" }.count
        case .decision: return projectScopedItems.filter { $0.kind == "decision" }.count
        }
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        VStack(spacing: 0) {
            // 1. Top Search Header (exact match to Android Zhihu header)
            HStack(spacing: 10) {
                Button(action: onOpenMenu) {
                    Image(systemName: "line.3.horizontal")
                        .font(.system(size: 19, weight: .semibold))
                        .foregroundStyle(p.title)
                        .frame(width: 34, height: 34)
                }
                .buttonStyle(.plain)

                Button {
                    showSearch = true
                } label: {
                    HStack(spacing: 8) {
                        Image(systemName: "magnifyingglass")
                            .font(.system(size: 14))
                            .foregroundStyle(p.muted)
                        Text(latestUnread?.title ?? NSLocalizedString("simple_search_hint", comment: ""))
                            .font(.system(size: 13.5))
                            .foregroundStyle(p.muted)
                            .lineLimit(1)
                        Spacer(minLength: 4)
                        Text(NSLocalizedString("simple_search_btn", comment: ""))
                            .font(.system(size: 13, weight: .semibold))
                            .foregroundStyle(.white)
                            .padding(.horizontal, 14)
                            .padding(.vertical, 6)
                            .background(p.brandBlue)
                            .clipShape(Capsule())
                    }
                    .padding(.leading, 12)
                    .padding(.trailing, 3)
                    .padding(.vertical, 3)
                    .background(p.surface)
                    .clipShape(Capsule())
                    .overlay(Capsule().stroke(p.brandBlue.opacity(0.65), lineWidth: 1.1))
                }
                .buttonStyle(.plain)
            }
            .padding(.horizontal, 12)
            .padding(.top, 8)
            .padding(.bottom, 6)
            .background(p.chrome)

            // 2. Sub-tabs strip (推荐 | 热榜 | 验收 | 审批 | 决策)
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 18) {
                    ForEach(SubTab.allCases) { tab in
                        let active = (subTab == tab)
                        let count = badgeCount(for: tab)
                        Button {
                            subTab = tab
                        } label: {
                            VStack(spacing: 6) {
                                HStack(spacing: 4) {
                                    Text(tabLabel(tab))
                                        .font(.system(size: active ? 16 : 15, weight: active ? .bold : .regular))
                                        .foregroundStyle(active ? p.title : p.muted)
                                    if count > 0 {
                                        ArkUnreadBadge(count: count)
                                    }
                                }
                                Capsule()
                                    .fill(active ? p.brandBlue : Color.clear)
                                    .frame(width: 22, height: 3)
                            }
                            .padding(.top, 4)
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal, 16)
            }
            .background(p.chrome)

            ArkHairline()

            // 3. Unread Ticker Bar (when unread exists)
            if let unread = latestUnread {
                Button {
                    selectedDetailItem = unread
                } label: {
                    HStack(spacing: 8) {
                        Text(NSLocalizedString("feed_unread_chip", comment: ""))
                            .font(.system(size: 11.5, weight: .semibold))
                            .foregroundStyle(p.roleBase(.error))
                            .padding(.horizontal, 8)
                            .padding(.vertical, 3)
                            .background(p.roleBg(.error))
                            .clipShape(Capsule())
                        Text(unread.title)
                            .font(.system(size: 13.5, weight: .medium))
                            .foregroundStyle(p.title)
                            .lineLimit(1)
                        Spacer(minLength: 4)
                        Text(ArkTimeFormat.relative(unread.updatedAt))
                            .font(.system(size: 12))
                            .foregroundStyle(p.muted)
                        Image(systemName: "chevron.right")
                            .font(.system(size: 11))
                            .foregroundStyle(p.muted)
                    }
                    .padding(.horizontal, 14)
                    .padding(.vertical, 9)
                    .background(p.chrome)
                }
                .buttonStyle(.plain)
                ArkHairline()
            }

            // 4. Feed Content (Zhihu Reading Stream OR Xiaohongshu 2-Column Waterfall)
            ScrollView {
                if store.isLoadingBoard && filteredItems.isEmpty {
                    VStack(spacing: 12) {
                        ProgressView()
                        Text(NSLocalizedString("loading", comment: ""))
                            .font(.system(size: 13.5))
                            .foregroundStyle(p.muted)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.top, 64)
                } else if filteredItems.isEmpty {
                    VStack(spacing: 10) {
                        Image(systemName: "checkmark.circle")
                            .font(.system(size: 38))
                            .foregroundStyle(p.muted.opacity(0.6))
                        Text(NSLocalizedString("feed_empty_title", comment: ""))
                            .font(.system(size: 15, weight: .semibold))
                            .foregroundStyle(p.title)
                        Text(NSLocalizedString("feed_empty_subtitle", comment: ""))
                            .font(.system(size: 13))
                            .foregroundStyle(p.muted)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.top, 72)
                } else if prefs.feedLayout == .waterfall {
                    waterfallGrid(items: filteredItems, palette: p)
                } else {
                    LazyVStack(spacing: 8) {
                        ForEach(Array(filteredItems.enumerated()), id: \.element.id) { idx, item in
                            zhihuCard(item, rank: subTab == .hot ? idx + 1 : nil, palette: p)
                        }
                    }
                    .padding(.bottom, 18)
                }
            }
            .background(p.canvas)
            .refreshable {
                await store.refreshAll(prefs: prefs, fresh: true)
            }
        }
        .background(p.canvas)
        .fullScreenCover(item: $selectedDetailItem) { item in
            NavigationStack {
                UnitDetailView(
                    store: store,
                    prefs: prefs,
                    feedItem: item,
                    onOpenWeb: onOpenWeb
                )
            }
        }
        .sheet(isPresented: $showSearch) {
            NavigationStack {
                FeedSearchView(store: store, prefs: prefs, onOpenWeb: onOpenWeb)
            }
        }
        .sheet(item: $sendBackItem) { item in
            NavigationStack {
                VStack(alignment: .leading, spacing: 12) {
                    Text(item.title)
                        .font(.system(size: 15, weight: .bold))
                        .foregroundStyle(p.title)
                    TextEditor(text: $sendBackReason)
                        .frame(minHeight: 110)
                        .padding(8)
                        .background(p.nestedReplyBg)
                        .clipShape(RoundedRectangle(cornerRadius: 10))
                        .overlay(RoundedRectangle(cornerRadius: 10).stroke(p.border, lineWidth: 1))
                    Spacer()
                }
                .padding(16)
                .navigationTitle(NSLocalizedString("needs_send_back", comment: ""))
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button(NSLocalizedString("action_cancel", comment: "")) { sendBackItem = nil }
                    }
                    ToolbarItem(placement: .confirmationAction) {
                        Button(NSLocalizedString("needs_send_back", comment: "")) {
                            let target = item
                            let reason = sendBackReason.trimmingCharacters(in: .whitespacesAndNewlines)
                            sendBackItem = nil
                            sendBackReason = ""
                            Task { await store.quickSendBack(item: target, reason: reason, prefs: prefs) }
                        }
                        .disabled(sendBackReason.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    }
                }
            }
            .presentationDetents([.medium])
        }
    }

    // MARK: - Zhihu Reading Feed Card (1:1 aligned to ZhihuReviewCardView.java)

    private func zhihuCard(_ item: FeedItem, rank: Int?, palette p: ArkPalette) -> some View {
        let aaRecord = store.visibleAutoApprovalRecord(for: item)
        let cardBg = item.unread ? p.roleBg(.unread) : p.surface
        let (stageLabel, stageFg, stageBg) = stageBadgeStyle(item, palette: p)
        let bookmarked = store.bookmarkedUids.contains(item.uid) || item.bookmarked

        return HStack(spacing: 0) {
            if item.unread {
                Rectangle()
                    .fill(p.roleSolid(.unread))
                    .frame(width: 3)
            }

            VStack(alignment: .leading, spacing: 9) {
                // Row 1: Title (+ Hot rank if Hot tab) + Stage Badge
                HStack(alignment: .top, spacing: 8) {
                    if let rank {
                        Text("\(rank)")
                            .font(.system(size: 13, weight: .bold))
                            .foregroundStyle(.white)
                            .frame(width: 22, height: 22)
                            .background(rank == 1 ? p.roleSolid(.error) : (rank == 2 ? p.roleSolid(.unread) : (rank == 3 ? p.roleSolid(.warn) : p.muted)))
                            .clipShape(RoundedRectangle(cornerRadius: 6))
                    }
                    Text(item.title)
                        .font(.system(size: 17, weight: .bold))
                        .foregroundStyle(p.title)
                        .lineLimit(2)
                        .fixedSize(horizontal: false, vertical: true)
                    Spacer(minLength: 6)
                    ArkStatusChip(stageLabel, foreground: stageFg, background: stageBg, fontSize: 12)
                }

                // Row 2: Author row (D-0925 anti-clipping: bounded left items, right P0/P1 & ... never clip)
                HStack(spacing: 6) {
                    HStack(spacing: 6) {
                        ArkAvatarCircle(name: item.authorLabel, size: 22)
                        Text(item.authorLabel)
                            .font(.system(size: 13.5, weight: .medium))
                            .foregroundStyle(p.title)
                            .lineLimit(1)
                        if let firstBranch = item.branches.first {
                            Text(firstBranch)
                                .font(.system(size: 11.5, weight: .medium))
                                .foregroundStyle(p.blue)
                                .lineLimit(1)
                                .padding(.horizontal, 7)
                                .padding(.vertical, 2)
                                .background(p.blueSoft)
                                .clipShape(RoundedRectangle(cornerRadius: 5))
                                .frame(maxWidth: 110, alignment: .leading)
                        }
                        if !item.projectName.isEmpty {
                            Text("· \(item.projectName)")
                                .font(.system(size: 12.5))
                                .foregroundStyle(p.muted)
                                .lineLimit(1)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)

                    if item.isCriticalImportance || item.isHighImportance {
                        ArkStatusChip(
                            item.importance,
                            foreground: item.isCriticalImportance ? p.roleBase(.error) : p.roleBase(.warn),
                            background: item.isCriticalImportance ? p.roleBg(.error) : p.roleBg(.warn),
                            fontSize: 11
                        )
                    }

                    Menu {
                        Button(NSLocalizedString("open_in_web", comment: ""), action: onOpenWeb)
                        Button(NSLocalizedString("action_bookmark", comment: "")) {
                            store.toggleBookmark(item.uid)
                        }
                    } label: {
                        Image(systemName: "ellipsis")
                            .font(.system(size: 13))
                            .foregroundStyle(p.muted)
                            .frame(width: 24, height: 24)
                    }
                }

                // Row 3: Excerpt + "… 阅读全文"
                if !item.excerpt.isEmpty {
                    VStack(alignment: .leading, spacing: 3) {
                        Text(item.excerpt)
                            .font(.system(size: 14.5))
                            .foregroundStyle(p.body)
                            .lineLimit(3)
                            .lineSpacing(3)
                        Text(NSLocalizedString("simple_read_more", comment: ""))
                            .font(.system(size: 13.5, weight: .medium))
                            .foregroundStyle(p.blue)
                    }
                }

                // Row 4: Media Strip (supports review_group aggregated media per T-1043)
                if !item.media.isEmpty {
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 8) {
                            ForEach(item.media.prefix(4)) { m in
                                ArkAuthenticatedImage(
                                    url: m.thumbUrl,
                                    baseUrl: store.server.serverUrl,
                                    token: store.session.token,
                                    deviceId: store.deviceId
                                )
                                .frame(width: 112, height: 76)
                                .clipShape(RoundedRectangle(cornerRadius: 8))
                                .overlay(RoundedRectangle(cornerRadius: 8).stroke(p.border, lineWidth: 0.6))
                            }
                        }
                    }
                }

                // Row 5: Auto-Approval Guarded Banner (T-1060 cross-stage isolated!)
                if let rec = aaRecord {
                    autoApprovalBanner(rec, palette: p)
                }

                // Row 6: Zhihu Inline Action Row
                HStack(spacing: 12) {
                    Button {
                        Task { await store.quickApproveOrAccept(item: item, prefs: prefs) }
                    } label: {
                        HStack(spacing: 4) {
                            Image(systemName: "arrowtriangle.up")
                                .font(.system(size: 11, weight: .semibold))
                            Text(primaryActionLabel(item))
                                .font(.system(size: 13, weight: .semibold))
                        }
                        .foregroundStyle(p.blue)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 6)
                        .background(p.blueSoft)
                        .clipShape(Capsule())
                    }
                    .buttonStyle(.plain)

                    Button {
                        sendBackReason = ""
                        sendBackItem = item
                    } label: {
                        HStack(spacing: 4) {
                            Image(systemName: "arrowtriangle.down")
                                .font(.system(size: 10))
                            Text(NSLocalizedString("needs_send_back", comment: ""))
                                .font(.system(size: 13))
                        }
                        .foregroundStyle(p.muted)
                    }
                    .buttonStyle(.plain)

                    Button {
                        selectedDetailItem = item
                    } label: {
                        HStack(spacing: 4) {
                            Image(systemName: "bubble.left")
                                .font(.system(size: 12.5))
                            Text(item.commentCount > 0 ? "\(item.commentCount)" : NSLocalizedString("action_reply", comment: ""))
                                .font(.system(size: 13))
                        }
                        .foregroundStyle(p.muted)
                    }
                    .buttonStyle(.plain)

                    Button {
                        store.toggleBookmark(item.uid)
                    } label: {
                        Image(systemName: bookmarked ? "star.fill" : "star")
                            .font(.system(size: 13.5))
                            .foregroundStyle(bookmarked ? p.roleBase(.warn) : p.muted)
                    }
                    .buttonStyle(.plain)

                    Spacer()

                    Text(ArkTimeFormat.relative(item.updatedAt))
                        .font(.system(size: 12))
                        .foregroundStyle(p.muted)
                }
                .padding(.top, 2)
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 13)
        }
        .background(cardBg)
        .contentShape(Rectangle())
        .onTapGesture {
            selectedDetailItem = item
            Task { await store.markItemSeen(item) }
        }
    }

    // MARK: - Xiaohongshu 2-Column Waterfall Grid

    private func waterfallGrid(items: [FeedItem], palette p: ArkPalette) -> some View {
        let left = items.enumerated().filter { $0.offset % 2 == 0 }.map(\.element)
        let right = items.enumerated().filter { $0.offset % 2 == 1 }.map(\.element)
        return HStack(alignment: .top, spacing: 8) {
            LazyVStack(spacing: 8) {
                ForEach(left) { item in waterfallCard(item, palette: p) }
            }
            .frame(minWidth: 0, maxWidth: .infinity)
            LazyVStack(spacing: 8) {
                ForEach(right) { item in waterfallCard(item, palette: p) }
            }
            .frame(minWidth: 0, maxWidth: .infinity)
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 8)
    }

    private func waterfallCard(_ item: FeedItem, palette p: ArkPalette) -> some View {
        let (stageLabel, stageFg, stageBg) = stageBadgeStyle(item, palette: p)
        let isBundle = (item.targetKind == .reviewGroup)
        let overlayLabel = isBundle ? NSLocalizedString("stage_delivery_bundle", comment: "") : stageLabel

        return VStack(alignment: .leading, spacing: 0) {
            if let cover = item.media.first {
                // Xiaohongshu cover image with Android-exact top-left stage badge (`[• 交付包]`)
                // and top-right multi-image counter (`1/N`) matching t1043_04_waterfall_delivery_media.png
                ZStack(alignment: .top) {
                    Color.clear
                        .frame(height: 152)
                        .frame(maxWidth: .infinity)
                        .overlay {
                            ArkAuthenticatedImage(
                                url: cover.thumbUrl,
                                baseUrl: store.server.serverUrl,
                                token: store.session.token,
                                deviceId: store.deviceId
                            )
                        }
                        .clipped()

                    HStack(alignment: .top) {
                        HStack(spacing: 4) {
                            if item.unread {
                                Circle()
                                    .fill(p.roleSolid(.unread))
                                    .frame(width: 6.5, height: 6.5)
                            }
                            Text(overlayLabel)
                                .font(.system(size: 11, weight: .semibold))
                                .foregroundStyle(stageFg)
                        }
                        .padding(.horizontal, 8)
                        .padding(.vertical, 3.5)
                        .background(stageBg.opacity(0.95))
                        .clipShape(Capsule())

                        Spacer(minLength: 4)

                        if item.media.count > 1 {
                            Text("1/\(item.media.count)")
                                .font(.system(size: 10.5, weight: .semibold))
                                .foregroundStyle(Color.white)
                                .padding(.horizontal, 7)
                                .padding(.vertical, 3)
                                .background(Color.black.opacity(0.62))
                                .clipShape(Capsule())
                        }
                    }
                    .padding(8)
                }

                VStack(alignment: .leading, spacing: 7) {
                    Text(item.title)
                        .font(.system(size: 14.5, weight: .bold))
                        .foregroundStyle(p.title)
                        .lineLimit(2)
                        .fixedSize(horizontal: false, vertical: true)

                    HStack(spacing: 5) {
                        ArkAvatarCircle(name: item.authorLabel, size: 18)
                        Text(item.authorLabel)
                            .font(.system(size: 11.5))
                            .foregroundStyle(p.muted)
                            .lineLimit(1)
                        Spacer(minLength: 4)
                        Text(ArkTimeFormat.relative(item.updatedAt))
                            .font(.system(size: 11))
                            .foregroundStyle(p.muted)
                    }
                }
                .padding(10)
            } else {
                VStack(alignment: .leading, spacing: 7) {
                    HStack(spacing: 5) {
                        HStack(spacing: 4) {
                            if item.unread {
                                Circle()
                                    .fill(p.roleSolid(.unread))
                                    .frame(width: 6, height: 6)
                            }
                            Text(stageLabel)
                                .font(.system(size: 10.5, weight: .semibold))
                                .foregroundStyle(stageFg)
                        }
                        .padding(.horizontal, 7.5)
                        .padding(.vertical, 3)
                        .background(stageBg)
                        .clipShape(Capsule())

                        if let branch = item.branches.first {
                            ArkStatusChip(branch, foreground: p.blue, background: p.blueSoft, fontSize: 10.5)
                        }
                        Spacer(minLength: 0)
                    }

                    Text(item.title)
                        .font(.system(size: 14.5, weight: .bold))
                        .foregroundStyle(p.title)
                        .lineLimit(3)

                    if !item.excerpt.isEmpty {
                        Text(item.excerpt)
                            .font(.system(size: 12))
                            .foregroundStyle(p.muted)
                            .lineLimit(2)
                    }

                    HStack(spacing: 5) {
                        ArkAvatarCircle(name: item.authorLabel, size: 18)
                        Text(item.authorLabel)
                            .font(.system(size: 11.5))
                            .foregroundStyle(p.muted)
                            .lineLimit(1)
                        Spacer(minLength: 4)
                        Text(ArkTimeFormat.relative(item.updatedAt))
                            .font(.system(size: 11))
                            .foregroundStyle(p.muted)
                    }
                }
                .padding(10)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(item.unread && item.media.isEmpty ? p.roleBg(.unread) : p.surface)
        .clipShape(RoundedRectangle(cornerRadius: 11))
        .overlay(RoundedRectangle(cornerRadius: 11).stroke(p.border.opacity(0.75), lineWidth: 0.7))
        .shadow(color: .black.opacity(scheme == .dark ? 0.2 : 0.05), radius: 3, y: 1)
        .contentShape(Rectangle())
        .onTapGesture {
            selectedDetailItem = item
        }
    }

    private func autoApprovalBanner(_ rec: AutoApprovalGuard.Record, palette p: ArkPalette) -> some View {
        let isRedline = rec.isRedlineBlocked
        let fg = isRedline ? p.roleBase(.error) : p.roleBase(.info)
        let bg = isRedline ? p.roleBg(.error) : p.roleBg(.info)
        let border = isRedline ? p.roleBase(.error).opacity(0.65) : p.roleBorder(.info)
        let headline = isRedline
            ? (rec.redlineHits.first ?? NSLocalizedString("aa_redline_blocked_default", comment: ""))
            : (rec.isPendingCooldown ? NSLocalizedString("aa_pending_cooldown", comment: "") : NSLocalizedString("aa_assistant_note", comment: ""))

        return VStack(alignment: .leading, spacing: 3) {
            Text(headline)
                .font(.system(size: 13.5, weight: .semibold))
                .foregroundStyle(fg)
            if !rec.rationale.isEmpty {
                Text(rec.rationale)
                    .font(.system(size: 12.5))
                    .foregroundStyle(p.body)
                    .lineLimit(2)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 9)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(bg)
        .clipShape(RoundedRectangle(cornerRadius: 10))
        .overlay(RoundedRectangle(cornerRadius: 10).stroke(border, lineWidth: 1))
    }

    private func stageBadgeStyle(_ item: FeedItem, palette p: ArkPalette) -> (String, Color, Color) {
        switch item.kind {
        case "approval":
            return (NSLocalizedString("stage_approval", comment: ""), p.roleBase(.info), p.roleBg(.info))
        case "decision":
            return (NSLocalizedString("stage_decision", comment: ""), p.roleBase(.warn), p.roleBg(.warn))
        case "acceptance":
            return (NSLocalizedString("stage_acceptance", comment: ""), p.roleBase(.ok), p.roleBg(.ok))
        default:
            return (item.status, p.muted, p.pillBg)
        }
    }

    private func primaryActionLabel(_ item: FeedItem) -> String {
        switch item.kind {
        case "approval": return NSLocalizedString("needs_approve", comment: "")
        case "decision": return NSLocalizedString("needs_kind_decision", comment: "")
        default: return NSLocalizedString("simple_action_accept", comment: "")
        }
    }

    private func tabLabel(_ tab: SubTab) -> String {
        switch tab {
        case .recommend: return NSLocalizedString("simple_tab_recommend", comment: "")
        case .hot: return NSLocalizedString("simple_tab_hot", comment: "")
        case .acceptance: return NSLocalizedString("simple_tab_accept", comment: "")
        case .approval: return NSLocalizedString("simple_tab_approval", comment: "")
        case .decision: return NSLocalizedString("simple_tab_decision", comment: "")
        }
    }
}

// MARK: - Search Screen (aligned to SimpleSearchActivity.java)

public struct FeedSearchView: View {
    @ObservedObject var store: WorkspaceStore
    @ObservedObject var prefs: ArkAppPreferences
    public let onOpenWeb: () -> Void

    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @State private var query = ""
    @State private var results: [FeedItem] = []
    @State private var isSearching = false
    @State private var selectedItem: FeedItem?

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                HStack(spacing: 6) {
                    Image(systemName: "magnifyingglass")
                        .foregroundStyle(p.muted)
                    TextField(NSLocalizedString("simple_search_hint", comment: ""), text: $query)
                        .submitLabel(.search)
                        .onSubmit { runSearch() }
                    if !query.isEmpty {
                        Button {
                            query = ""
                            results = []
                        } label: {
                            Image(systemName: "xmark.circle.fill")
                                .foregroundStyle(p.muted)
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(p.pillBg)
                .clipShape(Capsule())

                Button(NSLocalizedString("simple_search_btn", comment: "")) {
                    runSearch()
                }
                .font(.system(size: 14, weight: .semibold))
                .foregroundStyle(p.blue)
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            .background(p.chrome)

            ArkHairline()

            if isSearching {
                ProgressView()
                    .padding(.top, 48)
                Spacer()
            } else {
                List(displayItems) { item in
                    Button {
                        selectedItem = item
                    } label: {
                        VStack(alignment: .leading, spacing: 4) {
                            HStack {
                                Text(item.uid)
                                    .font(.caption.monospaced())
                                    .foregroundStyle(p.blue)
                                Spacer()
                                Text(ArkTimeFormat.relative(item.updatedAt))
                                    .font(.caption)
                                    .foregroundStyle(p.muted)
                            }
                            Text(item.title)
                                .font(.system(size: 15, weight: .semibold))
                                .foregroundStyle(p.title)
                            if !item.excerpt.isEmpty {
                                Text(item.excerpt)
                                    .font(.system(size: 13))
                                    .foregroundStyle(p.muted)
                                    .lineLimit(2)
                            }
                        }
                        .padding(.vertical, 4)
                    }
                }
                .listStyle(.plain)
            }
        }
        .navigationTitle(NSLocalizedString("simple_search_btn", comment: ""))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .cancellationAction) {
                Button(NSLocalizedString("action_cancel", comment: "")) { dismiss() }
            }
        }
        .fullScreenCover(item: $selectedItem) { item in
            NavigationStack {
                UnitDetailView(store: store, prefs: prefs, feedItem: item, onOpenWeb: onOpenWeb)
            }
        }
    }

    private var displayItems: [FeedItem] {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if !results.isEmpty { return results }
        if q.isEmpty { return store.board.feedItems }
        return store.board.feedItems.filter {
            $0.title.lowercased().contains(q)
                || $0.uid.lowercased().contains(q)
                || $0.excerpt.lowercased().contains(q)
        }
    }

    private func runSearch() {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !q.isEmpty else { return }
        isSearching = true
        Task {
            defer { isSearching = false }
            if let remote = try? await store.client.searchUnits(projectId: store.effectiveProjectId, query: q) {
                results = remote
            }
        }
    }
}
