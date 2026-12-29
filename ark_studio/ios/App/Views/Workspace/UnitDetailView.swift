// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
import PDFKit
import WebKit
#if canImport(UIKit)
import UIKit
#endif
import ArkCore

/// Native review & unit detail screen aligned 1:1 with Android `SimpleFeedDetailActivity.java`:
/// - Review Focus card (stage badge, round, priority, branches, review_note callout, T-1060 guarded AA banner).
/// - Review Group members list (with inline media per T-1043).
/// - Interactive Decision options selector (for `decision` units).
/// - Markdown body via `ArkMarkdownView`.
/// - Media gallery with pinch-to-zoom `MediaLightboxView`.
/// - Native `PDFKit` & sandboxed read-only HTML attachment preview.
/// - Comments & annotations list with inline Reply and Resolve actions.
/// - Fixed bottom review action bar (Approve/Accept/Decide, Send Back, Comment).
public struct UnitDetailView: View {
    @ObservedObject var store: WorkspaceStore
    @ObservedObject var prefs: ArkAppPreferences
    public let uid: String
    public let projectId: String
    public let isReviewGroup: Bool
    public let reviewGroupId: String
    public let titleHint: String
    public let initialFeedItem: FeedItem?
    public let onOpenWeb: () -> Void

    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme

    @State private var detail: UnitDetail?
    @State private var isLoading = true
    @State private var errorMessage: String?
    @State private var isSubmittingAction = false
    @State private var selectedDecisionOption: String?
    @State private var showSendBackSheet = false
    @State private var sendBackReason = ""
    @State private var showCommentSheet = false
    @State private var replyToComment: UnitComment?
    @State private var commentDraft = ""
    @State private var lightboxMedia: FeedMediaRef?
    @State private var previewAttachment: AttachmentRef?

    public init(
        store: WorkspaceStore,
        prefs: ArkAppPreferences,
        feedItem: FeedItem,
        onOpenWeb: @escaping () -> Void
    ) {
        self.store = store
        self.prefs = prefs
        self.uid = feedItem.unitUid.isEmpty ? feedItem.uid : feedItem.unitUid
        self.projectId = feedItem.projectId.isEmpty ? store.effectiveProjectId : feedItem.projectId
        self.isReviewGroup = (feedItem.targetKind == .reviewGroup)
        self.reviewGroupId = feedItem.reviewGroupId.isEmpty ? feedItem.uid : feedItem.reviewGroupId
        self.titleHint = feedItem.title
        self.initialFeedItem = feedItem
        self.onOpenWeb = onOpenWeb
    }

    public init(
        store: WorkspaceStore,
        prefs: ArkAppPreferences,
        uid: String,
        projectId: String,
        titleHint: String = "",
        isReviewGroup: Bool = false,
        onOpenWeb: @escaping () -> Void
    ) {
        self.store = store
        self.prefs = prefs
        self.uid = uid
        self.projectId = projectId.isEmpty ? store.effectiveProjectId : projectId
        self.isReviewGroup = isReviewGroup
        self.reviewGroupId = isReviewGroup ? uid : ""
        self.titleHint = titleHint
        self.initialFeedItem = nil
        self.onOpenWeb = onOpenWeb
    }

    private var effectiveUid: String {
        detail?.uid ?? (isReviewGroup ? reviewGroupId : uid)
    }

    private var bookmarked: Bool {
        store.bookmarkedUids.contains(effectiveUid) || (detail?.bookmarked ?? initialFeedItem?.bookmarked ?? false)
    }

    private var needsReviewAction: Bool {
        guard !store.session.isReadOnly else { return false }
        if isReviewGroup {
            return (detail?.status ?? initialFeedItem?.status ?? "open") != "done"
        }
        let st = (detail?.status ?? initialFeedItem?.status ?? "").lowercased()
        let tp = (detail?.type ?? initialFeedItem?.unitType ?? "").lowercased()
        return st == "review" || (tp == "decision" && st == "open")
    }

    private var effectiveProjectTitle: String {
        if let name = initialFeedItem?.projectName, !name.isEmpty { return name }
        return store.effectiveProjectName
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        VStack(spacing: 0) {
            // Android-exact 2-line left-aligned Top Bar: [<] ProjectName / UID      [⋯]
            HStack(spacing: 10) {
                Button {
                    dismiss()
                } label: {
                    Image(systemName: "chevron.left")
                        .font(.system(size: 17, weight: .semibold))
                        .foregroundStyle(p.title)
                        .frame(width: 34, height: 34)
                }
                .buttonStyle(.plain)

                VStack(alignment: .leading, spacing: 1) {
                    Text(effectiveProjectTitle)
                        .font(.system(size: 17, weight: .bold))
                        .foregroundStyle(p.title)
                        .lineLimit(1)
                    Text(effectiveUid)
                        .font(.system(size: 12.5, design: .monospaced))
                        .foregroundStyle(p.muted)
                        .lineLimit(1)
                }

                Spacer()

                Menu {
                    Button {
                        store.toggleBookmark(effectiveUid)
                    } label: {
                        Label(
                            NSLocalizedString("action_bookmark", comment: ""),
                            systemImage: bookmarked ? "star.fill" : "star"
                        )
                    }
                    Button {
                        onOpenWeb()
                    } label: {
                        Label(NSLocalizedString("open_in_web", comment: ""), systemImage: "globe")
                    }
                } label: {
                    Image(systemName: "ellipsis")
                        .font(.system(size: 17, weight: .semibold))
                        .foregroundStyle(p.title)
                        .frame(width: 34, height: 34)
                }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 8)
            .background(p.chrome)

            ArkHairline()

            if isLoading && detail == nil {
                VStack(spacing: 12) {
                    ProgressView()
                    Text(NSLocalizedString("loading", comment: ""))
                        .font(.system(size: 13.5))
                        .foregroundStyle(p.muted)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let err = errorMessage, detail == nil {
                VStack(spacing: 12) {
                    Image(systemName: "exclamationmark.triangle")
                        .font(.system(size: 28))
                        .foregroundStyle(p.roleBase(.warn))
                    Text(err)
                        .font(.system(size: 14))
                        .foregroundStyle(p.body)
                        .multilineTextAlignment(.center)
                    ArkPillButton(
                        NSLocalizedString("action_retry", comment: ""),
                        foreground: .white,
                        background: p.brandBlue,
                        height: 36,
                        fullWidth: false
                    ) {
                        Task { await loadDetail() }
                    }
                }
                .padding(24)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 8) {
                        // Main full-width flat article surface (matches t1060_02 & t1060_03)
                        VStack(alignment: .leading, spacing: 14) {
                            reviewFocusCard(palette: p)

                            if let detail, detail.isReviewGroup, !detail.members.isEmpty {
                                reviewGroupMembersCard(detail: detail, palette: p)
                            }

                            if let detail, detail.type == "decision", !detail.decisionOptions.isEmpty {
                                decisionOptionsCard(detail: detail, palette: p)
                            }

                            if let bodyText = detail?.body ?? initialFeedItem?.bodyText,
                               !bodyText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                                bodyMarkdownCard(markdown: bodyText, palette: p)
                            }

                            let mediaList = detail?.media ?? initialFeedItem?.media ?? []
                            if !mediaList.isEmpty {
                                mediaGalleryCard(media: mediaList, palette: p)
                            }

                            if let attachments = detail?.attachments, !attachments.isEmpty {
                                attachmentsCard(attachments: attachments, palette: p)
                            }
                        }
                        .padding(.horizontal, 16)
                        .padding(.vertical, 16)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(p.surface)

                        commentsCard(comments: detail?.comments ?? [], palette: p)
                    }
                    .padding(.bottom, 16)
                }
                .refreshable {
                    await loadDetail()
                }
            }

            ArkHairline()
            bottomActionBar(palette: p)
        }
        .background(p.canvas.ignoresSafeArea())
        .toolbar(.hidden, for: .navigationBar)
        .task {
            if let initial = initialFeedItem {
                await store.markItemSeen(initial)
            }
            await loadDetail()
        }
        .sheet(isPresented: $showSendBackSheet) {
            sendBackSheet(palette: p)
        }
        .sheet(isPresented: $showCommentSheet) {
            commentComposerSheet(palette: p)
        }
        .fullScreenCover(item: $lightboxMedia) { item in
            MediaLightboxView(
                media: item,
                baseUrl: store.server.serverUrl,
                token: store.session.token,
                deviceId: store.deviceId
            )
        }
        .sheet(item: $previewAttachment) { attachment in
            AttachmentPreviewSheet(
                attachment: attachment,
                client: store.client
            )
        }
    }

    // MARK: - Review Header & Focus Callout (1:1 SimpleFeedDetailActivity.java)

    @ViewBuilder
    private func reviewFocusCard(palette p: ArkPalette) -> some View {
        let title = (detail?.title.isEmpty == false ? detail?.title : nil) ?? (titleHint.isEmpty ? effectiveUid : titleHint)
        let round = max(1, detail?.round ?? initialFeedItem?.round ?? 1)
        let author = detail?.author ?? initialFeedItem?.authorLabel ?? ""
        let updatedAt = detail?.updatedAt ?? initialFeedItem?.updatedAt ?? ""
        let reviewNote = detail?.reviewNote ?? initialFeedItem?.reviewNote ?? ""
        let branches = detail?.branches ?? initialFeedItem?.branches ?? []
        let (stageLabel, stageFg, stageBg) = stageBadge(palette: p)
        let aaRecord: AutoApprovalGuard.Record? = {
            if let d = detail {
                return store.visibleAutoApprovalRecord(for: d, projectId: projectId)
            }
            if let f = initialFeedItem {
                return store.visibleAutoApprovalRecord(for: f)
            }
            return nil
        }()

        VStack(alignment: .leading, spacing: 12) {
            // 1. Large Bold Title
            Text(title)
                .font(.system(size: 21, weight: .bold))
                .foregroundStyle(p.title)
                .lineSpacing(3)
                .fixedSize(horizontal: false, vertical: true)

            // 2. Author Row: [Avatar] Author [对话 ›]     [待验收 / 待审批]
            HStack(spacing: 8) {
                if !author.isEmpty {
                    ArkAvatarCircle(name: author, size: 32)
                    Text(author)
                        .font(.system(size: 15.5, weight: .semibold))
                        .foregroundStyle(p.title)
                        .lineLimit(1)

                    Button {
                        replyToComment = nil
                        commentDraft = ""
                        showCommentSheet = true
                    } label: {
                        HStack(spacing: 2) {
                            Text(NSLocalizedString("detail_chat_chip", comment: ""))
                                .font(.system(size: 12, weight: .medium))
                            Image(systemName: "chevron.right")
                                .font(.system(size: 9, weight: .semibold))
                        }
                        .foregroundStyle(p.blue)
                        .padding(.horizontal, 9)
                        .padding(.vertical, 4)
                        .background(p.blueSoft)
                        .clipShape(Capsule())
                    }
                    .buttonStyle(.plain)
                }

                Spacer(minLength: 4)

                ArkStatusChip(stageLabel, foreground: stageFg, background: stageBg, fontSize: 12.5)
            }

            // 3. Metadata Row 1: Branch pill + Project name + UID pill
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    ForEach(branches, id: \.self) { b in
                        Text(b)
                            .font(.system(size: 12.5, weight: .medium))
                            .foregroundStyle(p.blue)
                            .padding(.horizontal, 9)
                            .padding(.vertical, 3.5)
                            .background(p.blueSoft)
                            .clipShape(RoundedRectangle(cornerRadius: 6))
                    }
                    Text(effectiveProjectTitle)
                        .font(.system(size: 13))
                        .foregroundStyle(p.muted)
                    Text(effectiveUid)
                        .font(.system(size: 12.5, weight: .medium, design: .monospaced))
                        .foregroundStyle(p.muted)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 3)
                        .background(p.pillBg)
                        .clipShape(RoundedRectangle(cornerRadius: 6))
                }
            }

            // 4. Metadata Row 2: Round pill + Updated time pill
            HStack(spacing: 8) {
                Text(String(format: NSLocalizedString("detail_round_fmt", comment: ""), round))
                    .font(.system(size: 12.5, weight: .medium))
                    .foregroundStyle(p.blue)
                    .padding(.horizontal, 9)
                    .padding(.vertical, 3.5)
                    .background(p.blueSoft)
                    .clipShape(RoundedRectangle(cornerRadius: 6))

                if !updatedAt.isEmpty {
                    Text(String(format: NSLocalizedString("detail_updated_fmt", comment: ""), ArkTimeFormat.relative(updatedAt)))
                        .font(.system(size: 12.5))
                        .foregroundStyle(p.muted)
                        .padding(.horizontal, 9)
                        .padding(.vertical, 3.5)
                        .background(p.pillBg)
                        .clipShape(RoundedRectangle(cornerRadius: 6))
                        .lineLimit(1)
                }
                Spacer(minLength: 0)
            }

            // 5. Strictly stage-isolated Auto-Approval Redline Box (T-1060)
            if let rec = aaRecord {
                autoApprovalBanner(rec, palette: p)
            }

            // 6. Review Focus Callout with 3pt solid blue left vertical accent bar (exact Android parity)
            if !reviewNote.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                HStack(spacing: 0) {
                    Rectangle()
                        .fill(p.brandBlue)
                        .frame(width: 3.5)

                    VStack(alignment: .leading, spacing: 6) {
                        Text(NSLocalizedString("detail_review_focus", comment: ""))
                            .font(.system(size: 13.5, weight: .bold))
                            .foregroundStyle(p.blue)
                        ArkMarkdownView(reviewNote)
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 12)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .background(p.calloutBg)
                .clipShape(RoundedRectangle(cornerRadius: 8))
            }
        }
    }

    private func autoApprovalBanner(_ rec: AutoApprovalGuard.Record, palette p: ArkPalette) -> some View {
        let isRedline = rec.isRedlineBlocked
        let fg = isRedline ? p.roleBase(.error) : p.roleBase(.info)
        let bg = isRedline ? p.roleBg(.error) : p.roleBg(.info)
        let border = isRedline ? p.roleBase(.error).opacity(0.7) : p.roleBorder(.info)
        let headline: String = {
            if isRedline {
                return rec.redlineHits.isEmpty
                    ? NSLocalizedString("aa_redline_blocked_default", comment: "")
                    : rec.redlineHits.joined(separator: "、")
            }
            if rec.isPendingCooldown {
                return NSLocalizedString("aa_pending_cooldown", comment: "")
            }
            return rec.rationale.isEmpty ? NSLocalizedString("aa_assistant_note", comment: "") : rec.rationale
        }()

        return VStack(alignment: .leading, spacing: 4) {
            Text(headline)
                .font(.system(size: 13.5, weight: .bold))
                .foregroundStyle(fg)
            if !rec.rationale.isEmpty && isRedline {
                Text(rec.rationale)
                    .font(.system(size: 13))
                    .foregroundStyle(p.body)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(bg)
        .clipShape(RoundedRectangle(cornerRadius: 10))
        .overlay(RoundedRectangle(cornerRadius: 10).stroke(border, lineWidth: 1))
    }

    // MARK: - Review Group Members (T-1043)

    private func reviewGroupMembersCard(detail: UnitDetail, palette p: ArkPalette) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("\(NSLocalizedString("detail_group_members", comment: "")) (\(detail.members.count))")
                .font(.system(size: 14, weight: .bold))
                .foregroundStyle(p.title)

            ForEach(detail.members) { member in
                VStack(alignment: .leading, spacing: 6) {
                    HStack(spacing: 6) {
                        ArkStatusChip(member.uid, foreground: p.blue, background: p.blueSoft, fontSize: 11)
                        if !member.type.isEmpty {
                            ArkStatusChip(member.type, foreground: p.muted, background: p.pillBg, fontSize: 10.5)
                        }
                        Spacer()
                        if let outcome = member.outcome, !outcome.isEmpty {
                            ArkStatusChip(outcome, foreground: p.roleBase(.ok), background: p.roleBg(.ok), fontSize: 10.5)
                        } else if !member.status.isEmpty {
                            Text(member.status)
                                .font(.system(size: 11.5))
                                .foregroundStyle(p.muted)
                        }
                    }
                    Text(member.title)
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(p.title)
                    if !member.excerpt.isEmpty {
                        Text(member.excerpt)
                            .font(.system(size: 13))
                            .foregroundStyle(p.body)
                            .lineLimit(3)
                    }
                    if !member.media.isEmpty {
                        ScrollView(.horizontal, showsIndicators: false) {
                            HStack(spacing: 8) {
                                ForEach(member.media) { m in
                                    Button {
                                        lightboxMedia = m
                                    } label: {
                                        ArkAuthenticatedImage(
                                            url: m.thumbUrl.isEmpty ? m.url : m.thumbUrl,
                                            baseUrl: store.server.serverUrl,
                                            token: store.session.token,
                                            deviceId: store.deviceId
                                        )
                                        .frame(width: 110, height: 78)
                                        .clipShape(RoundedRectangle(cornerRadius: 8))
                                    }
                                    .buttonStyle(.plain)
                                }
                            }
                        }
                    }
                }
                .padding(10)
                .background(p.nestedReplyBg)
                .clipShape(RoundedRectangle(cornerRadius: 10))
            }
        }
        .padding(.top, 4)
    }

    // MARK: - Decision Options

    private func decisionOptionsCard(detail: UnitDetail, palette p: ArkPalette) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(NSLocalizedString("detail_decision_options", comment: ""))
                .font(.system(size: 16, weight: .bold))
                .foregroundStyle(p.title)
            ArkHairline()

            ForEach(detail.decisionOptions, id: \.self) { opt in
                let selected = (selectedDecisionOption == opt)
                Button {
                    selectedDecisionOption = opt
                } label: {
                    HStack(alignment: .top, spacing: 10) {
                        Image(systemName: selected ? "checkmark.circle.fill" : "circle")
                            .font(.system(size: 18))
                            .foregroundStyle(selected ? p.brandBlue : p.muted)
                            .padding(.top, 1)
                        Text(opt)
                            .font(.system(size: 14.5, weight: selected ? .semibold : .regular))
                            .foregroundStyle(p.title)
                            .multilineTextAlignment(.leading)
                        Spacer()
                    }
                    .padding(11)
                    .background(selected ? p.blueSoft : p.nestedReplyBg)
                    .clipShape(RoundedRectangle(cornerRadius: 10))
                    .overlay(
                        RoundedRectangle(cornerRadius: 10)
                            .stroke(selected ? p.brandBlue : p.hairline, lineWidth: 1)
                    )
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.top, 4)
    }

    // MARK: - Markdown Body

    private func bodyMarkdownCard(markdown: String, palette p: ArkPalette) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            ArkMarkdownView(markdown)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.top, 2)
    }

    // MARK: - Media Gallery

    private func mediaGalleryCard(media: [FeedMediaRef], palette p: ArkPalette) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("\(NSLocalizedString("detail_media_heading", comment: "")) (\(media.count))")
                .font(.system(size: 15.5, weight: .bold))
                .foregroundStyle(p.title)
            ArkHairline()

            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 10) {
                    ForEach(media) { m in
                        Button {
                            lightboxMedia = m
                        } label: {
                            VStack(alignment: .leading, spacing: 4) {
                                ZStack(alignment: .bottomTrailing) {
                                    ArkAuthenticatedImage(
                                        url: m.thumbUrl.isEmpty ? m.url : m.thumbUrl,
                                        baseUrl: store.server.serverUrl,
                                        token: store.session.token,
                                        deviceId: store.deviceId
                                    )
                                    .frame(width: 220, height: 150)
                                    .clipShape(RoundedRectangle(cornerRadius: 10))

                                    if m.isVideo {
                                        Image(systemName: "play.circle.fill")
                                            .font(.system(size: 24))
                                            .foregroundStyle(.white)
                                            .padding(8)
                                    }
                                }
                                if !m.caption.isEmpty {
                                    Text(m.caption)
                                        .font(.system(size: 11.5))
                                        .foregroundStyle(p.muted)
                                        .lineLimit(2)
                                        .frame(width: 220, alignment: .leading)
                                }
                            }
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
        }
        .padding(.top, 4)
    }

    // MARK: - Attachments (PDFKit & Sandboxed HTML)

    private func attachmentsCard(attachments: [AttachmentRef], palette p: ArkPalette) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("\(NSLocalizedString("detail_attachments_heading", comment: "")) (\(attachments.count))")
                .font(.system(size: 15.5, weight: .bold))
                .foregroundStyle(p.title)
            ArkHairline()

            ForEach(attachments) { att in
                Button {
                    previewAttachment = att
                } label: {
                    HStack(spacing: 10) {
                        Image(systemName: att.isPDF ? "doc.richtext" : (att.isHTML ? "doc.text.magnifyingglass" : "paperclip"))
                            .font(.system(size: 16))
                            .foregroundStyle(p.blue)
                            .frame(width: 32, height: 32)
                            .background(p.blueSoft)
                            .clipShape(RoundedRectangle(cornerRadius: 8))
                        VStack(alignment: .leading, spacing: 2) {
                            Text(att.filename)
                                .font(.system(size: 13.5, weight: .medium))
                                .foregroundStyle(p.title)
                                .lineLimit(1)
                            if !att.caption.isEmpty {
                                Text(att.caption)
                                    .font(.system(size: 11.5))
                                    .foregroundStyle(p.muted)
                                    .lineLimit(1)
                            }
                        }
                        Spacer()
                        Image(systemName: "chevron.right")
                            .font(.system(size: 12, weight: .semibold))
                            .foregroundStyle(p.muted)
                    }
                    .padding(10)
                    .background(p.nestedReplyBg)
                    .clipShape(RoundedRectangle(cornerRadius: 10))
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.top, 4)
    }

    // MARK: - Comments & Annotations (Full-width flat section matching Android)

    private func commentsCard(comments: [UnitComment], palette p: ArkPalette) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 6) {
                Text("\(NSLocalizedString("detail_comments_heading", comment: ""))  \(comments.count)")
                    .font(.system(size: 17, weight: .bold))
                    .foregroundStyle(p.title)
                Spacer()
            }

            if comments.isEmpty {
                Text(NSLocalizedString("detail_no_comments", comment: ""))
                    .font(.system(size: 14))
                    .foregroundStyle(p.muted)
                    .padding(.vertical, 6)
            } else {
                ForEach(comments) { c in
                    VStack(alignment: .leading, spacing: 6) {
                        HStack(spacing: 6) {
                            ArkAvatarCircle(name: c.author, size: 22)
                            Text(c.author)
                                .font(.system(size: 13, weight: .semibold))
                                .foregroundStyle(p.title)
                                .lineLimit(1)
                            if !c.kind.isEmpty && c.kind != "comment" {
                                ArkStatusChip(c.kind, foreground: p.roleBase(.comment), background: p.roleBg(.comment), fontSize: 10.5)
                            }
                            if c.resolved {
                                ArkStatusChip(NSLocalizedString("detail_resolved", comment: ""), foreground: p.roleBase(.ok), background: p.roleBg(.ok), fontSize: 10.5)
                            }
                            Spacer()
                            if !c.createdAt.isEmpty {
                                Text(ArkTimeFormat.relative(c.createdAt))
                                    .font(.system(size: 11.5))
                                    .foregroundStyle(p.muted)
                            }
                        }

                        ArkMarkdownView(c.body)

                        if !store.session.isReadOnly && !isReviewGroup {
                            HStack(spacing: 14) {
                                Button {
                                    replyToComment = c
                                    commentDraft = ""
                                    showCommentSheet = true
                                } label: {
                                    Text(NSLocalizedString("action_reply", comment: ""))
                                        .font(.system(size: 12, weight: .medium))
                                        .foregroundStyle(p.blue)
                                }
                                .buttonStyle(.plain)

                                if !c.resolved {
                                    Button {
                                        Task { await resolve(comment: c) }
                                    } label: {
                                        Text(NSLocalizedString("detail_mark_resolved", comment: ""))
                                            .font(.system(size: 12, weight: .medium))
                                            .foregroundStyle(p.roleBase(.ok))
                                    }
                                    .buttonStyle(.plain)
                                }
                            }
                            .padding(.top, 2)
                        }
                    }
                    .padding(11)
                    .background(c.replyTo != nil ? p.nestedReplyBg : p.canvas)
                    .clipShape(RoundedRectangle(cornerRadius: 10))
                }
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(p.surface)
    }

    // MARK: - Bottom Action Bar (1:1 Android t1060_02 & t1060_03: [△ 验收] [▽ 退回]   [✎] ☆ 💬 0)

    private func bottomActionBar(palette p: ArkPalette) -> some View {
        let commentCount = detail?.comments.count ?? initialFeedItem?.commentCount ?? 0
        return HStack(spacing: 10) {
            if needsReviewAction {
                let isDecision = (detail?.type ?? initialFeedItem?.unitType) == "decision"
                let isApproval = (detail?.reviewKind ?? initialFeedItem?.kind) == "approval"
                let primaryTitle: String = {
                    if isDecision { return NSLocalizedString("detail_confirm_decision", comment: "") }
                    if isApproval { return NSLocalizedString("needs_approve", comment: "") }
                    return NSLocalizedString("simple_action_accept", comment: "")
                }()

                Button {
                    Task { await submitPrimaryApproval() }
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: "arrowtriangle.up")
                            .font(.system(size: 11, weight: .semibold))
                        Text(primaryTitle)
                            .font(.system(size: 14, weight: .semibold))
                            .lineLimit(1)
                    }
                    .foregroundStyle(p.blue)
                    .padding(.horizontal, 14)
                    .frame(height: 38)
                    .background(p.blueSoft)
                    .clipShape(Capsule())
                    .fixedSize(horizontal: true, vertical: false)
                }
                .buttonStyle(.plain)
                .disabled(isSubmittingAction || (isDecision && !(detail?.decisionOptions.isEmpty ?? true) && selectedDecisionOption == nil))

                if !isDecision {
                    Button {
                        sendBackReason = ""
                        showSendBackSheet = true
                    } label: {
                        HStack(spacing: 4) {
                            Image(systemName: "arrowtriangle.down")
                                .font(.system(size: 10.5))
                            Text(NSLocalizedString("needs_send_back", comment: ""))
                                .font(.system(size: 14, weight: .medium))
                                .lineLimit(1)
                        }
                        .foregroundStyle(p.muted)
                        .padding(.horizontal, 12)
                        .frame(height: 38)
                        .background(p.pillBg)
                        .clipShape(Capsule())
                        .fixedSize(horizontal: true, vertical: false)
                    }
                    .buttonStyle(.plain)
                    .disabled(isSubmittingAction)
                }
            }

            Spacer(minLength: 4)

            if !store.session.isReadOnly {
                Button {
                    replyToComment = nil
                    commentDraft = ""
                    showCommentSheet = true
                } label: {
                    Image(systemName: "pencil.line")
                        .font(.system(size: 16, weight: .medium))
                        .foregroundStyle(p.body)
                        .frame(width: 38, height: 38)
                        .background(p.pillBg)
                        .clipShape(Circle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(NSLocalizedString("action_reply", comment: ""))
            }

            Button {
                store.toggleBookmark(effectiveUid)
            } label: {
                Image(systemName: bookmarked ? "star.fill" : "star")
                    .font(.system(size: 18))
                    .foregroundStyle(bookmarked ? p.roleBase(.warn) : p.muted)
                    .frame(width: 32, height: 38)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(NSLocalizedString("action_bookmark", comment: ""))

            Button {
                replyToComment = nil
                commentDraft = ""
                showCommentSheet = true
            } label: {
                HStack(spacing: 4) {
                    Image(systemName: "bubble.left")
                        .font(.system(size: 16))
                    Text("\(commentCount)")
                        .font(.system(size: 14))
                }
                .foregroundStyle(p.muted)
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .background(p.chrome)
    }

    // MARK: - Sheets

    private func sendBackSheet(palette p: ArkPalette) -> some View {
        NavigationStack {
            VStack(alignment: .leading, spacing: 12) {
                Text(detail?.title ?? titleHint)
                    .font(.system(size: 15, weight: .bold))
                    .foregroundStyle(p.title)
                TextEditor(text: $sendBackReason)
                    .frame(minHeight: 120)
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
                    Button(NSLocalizedString("action_cancel", comment: "")) {
                        showSendBackSheet = false
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(NSLocalizedString("needs_send_back", comment: "")) {
                        let reason = sendBackReason.trimmingCharacters(in: .whitespacesAndNewlines)
                        showSendBackSheet = false
                        Task { await submitSendBack(reason: reason) }
                    }
                    .disabled(sendBackReason.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
        }
        .presentationDetents([.medium])
    }

    private func commentComposerSheet(palette p: ArkPalette) -> some View {
        NavigationStack {
            VStack(alignment: .leading, spacing: 12) {
                if let target = replyToComment {
                    Text("↳ \(target.author): \(target.body)")
                        .font(.system(size: 12.5))
                        .foregroundStyle(p.muted)
                        .lineLimit(2)
                        .padding(10)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(p.nestedReplyBg)
                        .clipShape(RoundedRectangle(cornerRadius: 8))
                }
                TextEditor(text: $commentDraft)
                    .frame(minHeight: 120)
                    .padding(8)
                    .background(p.nestedReplyBg)
                    .clipShape(RoundedRectangle(cornerRadius: 10))
                    .overlay(RoundedRectangle(cornerRadius: 10).stroke(p.border, lineWidth: 1))
                Spacer()
            }
            .padding(16)
            .navigationTitle(NSLocalizedString("action_reply", comment: ""))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(NSLocalizedString("action_cancel", comment: "")) {
                        showCommentSheet = false
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(NSLocalizedString("action_continue", comment: "")) {
                        let text = commentDraft.trimmingCharacters(in: .whitespacesAndNewlines)
                        let replyId = replyToComment?.id
                        showCommentSheet = false
                        Task { await postComment(body: text, replyTo: replyId) }
                    }
                    .disabled(commentDraft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
        }
        .presentationDetents([.medium])
    }

    // MARK: - Helpers & Actions

    private func stageBadge(palette p: ArkPalette) -> (String, Color, Color) {
        let type = detail?.type ?? initialFeedItem?.unitType ?? ""
        let rk = AutoApprovalGuard.normalizeReviewStage(detail?.reviewKind ?? initialFeedItem?.kind ?? "")
        if type == "decision" || rk == "decision" {
            return (NSLocalizedString("stage_decision", comment: ""), p.roleBase(.comment), p.roleBg(.comment))
        }
        if rk == "approval" {
            return (NSLocalizedString("stage_approval", comment: ""), p.roleBase(.warn), p.roleBg(.warn))
        }
        return (NSLocalizedString("stage_acceptance", comment: ""), p.roleBase(.ok), p.roleBg(.ok))
    }

    private func loadDetail() async {
        isLoading = true
        errorMessage = nil
        defer { isLoading = false }
        do {
            let loaded: UnitDetail
            if isReviewGroup {
                loaded = try await store.client.getReviewGroupDetail(groupId: reviewGroupId, projectId: projectId)
            } else {
                loaded = try await store.client.getUnitDetail(uid: uid, projectId: projectId)
            }
            detail = loaded
            if selectedDecisionOption == nil, let first = loaded.decisionOptions.first {
                selectedDecisionOption = first
            }
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func submitPrimaryApproval() async {
        isSubmittingAction = true
        defer { isSubmittingAction = false }
        do {
            if isReviewGroup {
                try await store.client.submitReviewGroupDecision(
                    groupId: reviewGroupId,
                    projectId: projectId,
                    outcome: "accepted",
                    note: ""
                )
            } else {
                let isDecision = (detail?.type ?? initialFeedItem?.unitType) == "decision"
                let isApproval = (detail?.reviewKind ?? initialFeedItem?.kind) == "approval"
                let nextStatus = isDecision ? "done" : (isApproval ? "active" : "done")
                let kind = isDecision ? "decided" : "accepted"
                let note = isDecision ? (selectedDecisionOption ?? "") : ""
                try await store.client.submitUnitAction(
                    uid: uid,
                    projectId: projectId,
                    commentBody: note,
                    commentKind: kind,
                    nextStatus: nextStatus
                )
            }
            store.showToast("\(NSLocalizedString("needs_outcome_accepted", comment: "")) · \(effectiveUid)")
            await store.refreshAll(prefs: prefs, fresh: true)
            dismiss()
        } catch {
            store.showToast(error.localizedDescription)
        }
    }

    private func submitSendBack(reason: String) async {
        isSubmittingAction = true
        defer { isSubmittingAction = false }
        do {
            if isReviewGroup {
                try await store.client.submitReviewGroupDecision(
                    groupId: reviewGroupId,
                    projectId: projectId,
                    outcome: "sent_back",
                    note: reason
                )
            } else {
                let isApproval = (detail?.reviewKind ?? initialFeedItem?.kind) == "approval"
                try await store.client.submitUnitAction(
                    uid: uid,
                    projectId: projectId,
                    commentBody: reason,
                    commentKind: "sent_back",
                    nextStatus: isApproval ? "open" : "active"
                )
            }
            store.showToast("\(NSLocalizedString("needs_outcome_sent_back", comment: "")) · \(effectiveUid)")
            await store.refreshAll(prefs: prefs, fresh: true)
            dismiss()
        } catch {
            store.showToast(error.localizedDescription)
        }
    }

    private func postComment(body: String, replyTo: Int?) async {
        do {
            try await store.client.postComment(uid: uid, projectId: projectId, body: body, replyTo: replyTo)
            await loadDetail()
        } catch {
            store.showToast(error.localizedDescription)
        }
    }

    private func resolve(comment: UnitComment) async {
        do {
            try await store.client.resolveComment(uid: uid, commentId: comment.id, projectId: projectId)
            await loadDetail()
        } catch {
            store.showToast(error.localizedDescription)
        }
    }
}

// MARK: - Pinch-to-Zoom Media Lightbox

public struct MediaLightboxView: View {
    public let media: FeedMediaRef
    public let baseUrl: String
    public let token: String
    public let deviceId: String

    @Environment(\.dismiss) private var dismiss
    @State private var scale: CGFloat = 1.0
    @State private var lastScale: CGFloat = 1.0

    public init(media: FeedMediaRef, baseUrl: String, token: String, deviceId: String) {
        self.media = media
        self.baseUrl = baseUrl
        self.token = token
        self.deviceId = deviceId
    }

    public var body: some View {
        ZStack(alignment: .topTrailing) {
            Color.black.ignoresSafeArea()

            VStack(spacing: 12) {
                Spacer()
                ArkAuthenticatedImage(
                    url: media.url,
                    baseUrl: baseUrl,
                    token: token,
                    deviceId: deviceId,
                    contentMode: .fit
                )
                .scaleEffect(scale)
                .gesture(
                    MagnificationGesture()
                        .onChanged { value in
                            scale = max(1.0, min(5.0, lastScale * value))
                        }
                        .onEnded { _ in
                            lastScale = scale
                        }
                )
                .onTapGesture(count: 2) {
                    withAnimation(.spring(response: 0.25)) {
                        scale = scale > 1.05 ? 1.0 : 2.5
                        lastScale = scale
                    }
                }
                Spacer()
                if !media.caption.isEmpty {
                    Text(media.caption)
                        .font(.system(size: 13.5))
                        .foregroundStyle(.white.opacity(0.9))
                        .padding(.horizontal, 16)
                        .padding(.bottom, 24)
                }
            }

            Button {
                dismiss()
            } label: {
                Image(systemName: "xmark.circle.fill")
                    .font(.system(size: 28))
                    .foregroundStyle(.white.opacity(0.85))
                    .padding(16)
            }
            .buttonStyle(.plain)
        }
    }
}

// MARK: - Attachment Preview (Native PDFKit + Sandboxed HTML)

public struct AttachmentPreviewSheet: View {
    public let attachment: AttachmentRef
    public let client: ArkApiClient

    @Environment(\.dismiss) private var dismiss
    @State private var data: Data?
    @State private var errorText: String?

    public init(attachment: AttachmentRef, client: ArkApiClient) {
        self.attachment = attachment
        self.client = client
    }

    public var body: some View {
        NavigationStack {
            Group {
                if let errorText {
                    VStack(spacing: 10) {
                        Image(systemName: "exclamationmark.triangle")
                            .font(.system(size: 28))
                            .foregroundStyle(.orange)
                        Text(errorText)
                            .font(.system(size: 13.5))
                            .multilineTextAlignment(.center)
                    }
                    .padding(24)
                } else if let data {
                    if attachment.isPDF {
                        PDFKitPreviewView(data: data)
                            .ignoresSafeArea(edges: .bottom)
                    } else if attachment.isHTML, let html = String(data: data, encoding: .utf8) {
                        SandboxedHTMLView(html: html)
                            .ignoresSafeArea(edges: .bottom)
                    } else if let text = String(data: data, encoding: .utf8) {
                        ScrollView {
                            Text(text)
                                .font(.system(size: 13, design: .monospaced))
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(14)
                        }
                    } else {
                        Text(String(format: NSLocalizedString("detail_binary_attachment", comment: ""), data.count))
                            .font(.system(size: 14))
                            .foregroundStyle(.secondary)
                    }
                } else {
                    ProgressView()
                }
            }
            .navigationTitle(attachment.filename)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(NSLocalizedString("action_done", comment: "")) { dismiss() }
                }
            }
            .task {
                do {
                    data = try await client.fetchData(pathOrUrl: attachment.url)
                } catch {
                    errorText = error.localizedDescription
                }
            }
        }
    }
}

#if canImport(UIKit)
private struct PDFKitPreviewView: UIViewRepresentable {
    let data: Data

    func makeUIView(context: Context) -> PDFView {
        let view = PDFView()
        view.autoScales = true
        view.displayMode = .singlePageContinuous
        view.displayDirection = .vertical
        view.document = PDFDocument(data: data)
        return view
    }

    func updateUIView(_ uiView: PDFView, context: Context) {
        if uiView.document == nil {
            uiView.document = PDFDocument(data: data)
        }
    }
}

private struct SandboxedHTMLView: UIViewRepresentable {
    let html: String

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> WKWebView {
        let cfg = WKWebViewConfiguration()
        cfg.defaultWebpagePreferences.allowsContentJavaScript = false
        let wv = WKWebView(frame: .zero, configuration: cfg)
        wv.navigationDelegate = context.coordinator
        let csp = "<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; style-src 'unsafe-inline'; img-src data:;\">"
        let safeHtml = html.contains("<head>")
            ? html.replacingOccurrences(of: "<head>", with: "<head>\(csp)")
            : "<!doctype html><html><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">\(csp)</head><body>\(html)</body></html>"
        wv.loadHTMLString(safeHtml, baseURL: nil)
        return wv
    }

    func updateUIView(_ uiView: WKWebView, context: Context) {}

    final class Coordinator: NSObject, WKNavigationDelegate {
        func webView(
            _ webView: WKWebView,
            decidePolicyFor navigationAction: WKNavigationAction,
            decisionHandler: @escaping (WKNavigationActionPolicy) -> Void
        ) {
            if navigationAction.navigationType == .other {
                decisionHandler(.allow)
            } else {
                decisionHandler(.cancel)
            }
        }
    }
}
#endif
