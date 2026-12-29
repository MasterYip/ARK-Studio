// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
import ArkCore

/// 1:1 SwiftUI port of Android `OfflineDemoActivity.java`:
/// Interactive offline demo review stream accessible before desktop pairing (and during App Store review).
/// Displays 3 realistic ARK review/approval/decision cards with inline accept/approve/decide/send-back,
/// detail preview sheet, 5-second dark floating undo toast bar, and reset-all on completion.
public struct OfflineDemoView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme

    private struct SampleCard: Identifiable {
        let id: Int
        let uid: String
        let project: String
        let stageLabel: String
        let title: String
        let summary: String
        let actionLabel: String
        let doneLabel: String
    }

    private enum CardState: Equatable {
        case pending
        case completed(String)
        case sentBack(String)

        var isPending: Bool {
            if case .pending = self { return true }
            return false
        }
    }

    @State private var states: [CardState] = [.pending, .pending, .pending]
    @State private var lastActionIndex: Int?
    @State private var undoMessage: String?
    @State private var undoTask: Task<Void, Never>?
    @State private var previewCardIndex: Int?

    public var onPairNow: (() -> Void)?

    public init(onPairNow: (() -> Void)? = nil) {
        self.onPairNow = onPairNow
    }

    private var cards: [SampleCard] {
        let rawKeys = [
            ("E-0104", "offline_demo_card1", "simple_action_accept", "needs_outcome_accepted"),
            ("T-0208", "offline_demo_card2", "needs_approve", "needs_approved"),
            ("D-0019", "offline_demo_card3", "needs_kind_decision", "needs_outcome_decided"),
        ]
        return rawKeys.enumerated().map { idx, tuple in
            let parts = NSLocalizedString(tuple.1, comment: "").components(separatedBy: "|")
            let project = parts.count > 0 ? parts[0] : "ARK"
            let stage = parts.count > 1 ? parts[1] : ""
            let title = parts.count > 2 ? parts[2] : tuple.0
            let summary = parts.count > 3 ? parts[3] : ""
            return SampleCard(
                id: idx,
                uid: tuple.0,
                project: project,
                stageLabel: stage,
                title: title,
                summary: summary,
                actionLabel: NSLocalizedString(tuple.2, comment: ""),
                doneLabel: NSLocalizedString(tuple.3, comment: "")
            )
        }
    }

    private var pendingCount: Int {
        states.filter(\.isPending).count
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        ZStack(alignment: .bottom) {
            VStack(spacing: 0) {
                // 48pt top chrome bar
                HStack(spacing: 6) {
                    Button {
                        dismiss()
                    } label: {
                        Image(systemName: "chevron.backward")
                            .font(.system(size: 17, weight: .semibold))
                            .foregroundStyle(p.title)
                            .frame(width: 40, height: 40)
                    }
                    .buttonStyle(.plain)

                    Text(NSLocalizedString("offline_demo_title", comment: ""))
                        .font(.system(size: 17, weight: .bold))
                        .foregroundStyle(p.title)
                        .lineLimit(1)
                    Spacer()
                }
                .padding(.horizontal, 6)
                .frame(height: 48)
                .background(p.chrome)

                ArkHairline()

                // Soft-blue demo banner + "Pair now" CTA
                HStack(spacing: 10) {
                    Text(NSLocalizedString("offline_demo_banner", comment: ""))
                        .font(.system(size: 12.5))
                        .foregroundStyle(p.blue)
                        .lineLimit(2)
                    Spacer(minLength: 4)
                    ArkPillButton(
                        NSLocalizedString("offline_demo_pair_now", comment: ""),
                        foreground: .white,
                        background: p.brandBlue,
                        fontSize: 12.5,
                        bold: true,
                        height: 30,
                        fullWidth: false
                    ) {
                        onPairNow?()
                        dismiss()
                    }
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .background(p.blueSoft)

                ScrollView {
                    VStack(alignment: .leading, spacing: 12) {
                        Button {
                            if pendingCount == 0 {
                                resetAll()
                            }
                        } label: {
                            Text(summaryText)
                                .font(.system(size: 13, weight: .medium))
                                .foregroundStyle(pendingCount == 0 ? p.blue : p.muted)
                                .padding(.horizontal, 2)
                        }
                        .buttonStyle(.plain)

                        ForEach(cards) { card in
                            demoCardView(card, palette: p)
                        }
                    }
                    .padding(.horizontal, 14)
                    .padding(.top, 12)
                    .padding(.bottom, 86)
                }
                .background(p.canvas)
            }

            if let undoMessage {
                HStack(spacing: 12) {
                    Text(undoMessage)
                        .font(.system(size: 13.5, weight: .medium))
                        .foregroundStyle(.white)
                        .lineLimit(1)
                    Spacer()
                    ArkPillButton(
                        NSLocalizedString("undo_action", comment: ""),
                        foreground: Color(argb: 0xFF93C5FD),
                        background: Color(argb: 0xFF28374E),
                        fontSize: 12.5,
                        bold: true,
                        height: 30,
                        fullWidth: false
                    ) {
                        undoLast()
                    }
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .background(Color(argb: 0xFF1E293B))
                .clipShape(RoundedRectangle(cornerRadius: 14))
                .overlay(RoundedRectangle(cornerRadius: 14).stroke(Color(argb: 0xFF334155), lineWidth: 1))
                .shadow(color: .black.opacity(0.22), radius: 10, y: 4)
                .padding(.horizontal, 14)
                .padding(.bottom, 16)
                .transition(.move(edge: .bottom).combined(with: .opacity))
            }
        }
        .background(p.canvas.ignoresSafeArea())
        .sheet(isPresented: Binding(
            get: { previewCardIndex != nil },
            set: { if !$0 { previewCardIndex = nil } }
        )) {
            if let idx = previewCardIndex, idx < cards.count {
                previewSheet(cards[idx], palette: p)
            }
        }
    }

    private var summaryText: String {
        if pendingCount == 0 {
            return NSLocalizedString("offline_demo_done", comment: "")
        }
        return String(format: NSLocalizedString("offline_demo_remaining", comment: ""), pendingCount)
    }

    private func demoCardView(_ card: SampleCard, palette p: ArkPalette) -> some View {
        let state = states[card.id]
        let pillFg: Color
        let pillBg: Color
        let pillText: String
        switch state {
        case .pending:
            pillFg = p.roleBase(.unread)
            pillBg = p.roleBg(.unread)
            pillText = card.stageLabel
        case .completed(let done):
            pillFg = p.roleBase(.ok)
            pillBg = p.roleBg(.ok)
            pillText = done
        case .sentBack(let back):
            pillFg = p.roleBase(.warn)
            pillBg = p.roleBg(.warn)
            pillText = back
        }

        return VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Text("\(card.project) · \(card.uid)")
                    .font(.system(size: 12, weight: .medium))
                    .foregroundStyle(p.muted)
                    .lineLimit(1)
                Spacer()
                ArkStatusChip(pillText, foreground: pillFg, background: pillBg, fontSize: 11.5)
            }

            Text(card.title)
                .font(.system(size: 16, weight: .bold))
                .foregroundStyle(p.title)
                .fixedSize(horizontal: false, vertical: true)

            Text(card.summary)
                .font(.system(size: 13.5))
                .foregroundStyle(p.muted)
                .lineSpacing(3)
                .fixedSize(horizontal: false, vertical: true)

            if state.isPending {
                HStack(spacing: 8) {
                    ArkPillButton(
                        card.actionLabel,
                        foreground: p.blue,
                        background: p.blueSoft,
                        fontSize: 13,
                        bold: true,
                        height: 36,
                        fullWidth: false
                    ) {
                        performAction(index: card.id, newState: .completed(card.doneLabel), label: card.doneLabel, uid: card.uid)
                    }

                    ArkPillButton(
                        NSLocalizedString("needs_send_back", comment: ""),
                        foreground: p.muted,
                        background: p.pillBg,
                        fontSize: 13,
                        bold: false,
                        height: 36,
                        fullWidth: false
                    ) {
                        let back = NSLocalizedString("needs_outcome_sent_back", comment: "")
                        performAction(index: card.id, newState: .sentBack(back), label: back, uid: card.uid)
                    }
                    Spacer()
                }
                .padding(.top, 4)
            }
        }
        .padding(.horizontal, 15)
        .padding(.vertical, 14)
        .background(p.surface)
        .clipShape(RoundedRectangle(cornerRadius: 14))
        .overlay(RoundedRectangle(cornerRadius: 14).stroke(p.border, lineWidth: 0.8))
        .contentShape(Rectangle())
        .onTapGesture {
            previewCardIndex = card.id
        }
    }

    private func previewSheet(_ card: SampleCard, palette p: ArkPalette) -> some View {
        let state = states[card.id]
        return NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    HStack {
                        ArkStatusChip(card.stageLabel, foreground: p.blue, background: p.blueSoft)
                        Text("\(card.project) · \(card.uid)")
                            .font(.system(size: 13))
                            .foregroundStyle(p.muted)
                    }
                    Text(card.title)
                        .font(.system(size: 20, weight: .bold))
                        .foregroundStyle(p.title)
                    Text(card.summary)
                        .font(.system(size: 15))
                        .foregroundStyle(p.body)
                        .lineSpacing(4)
                    if state.isPending {
                        HStack(spacing: 10) {
                            ArkPillButton(
                                card.actionLabel,
                                foreground: .white,
                                background: p.brandBlue,
                                fontSize: 14,
                                bold: true,
                                height: 42
                            ) {
                                performAction(index: card.id, newState: .completed(card.doneLabel), label: card.doneLabel, uid: card.uid)
                                previewCardIndex = nil
                            }
                            ArkPillButton(
                                NSLocalizedString("needs_send_back", comment: ""),
                                foreground: p.title,
                                background: p.pillBg,
                                fontSize: 14,
                                bold: false,
                                height: 42
                            ) {
                                let back = NSLocalizedString("needs_outcome_sent_back", comment: "")
                                performAction(index: card.id, newState: .sentBack(back), label: back, uid: card.uid)
                                previewCardIndex = nil
                            }
                        }
                        .padding(.top, 8)
                    }
                }
                .padding(18)
            }
            .background(p.canvas)
            .navigationTitle(card.uid)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(NSLocalizedString("action_done", comment: "")) {
                        previewCardIndex = nil
                    }
                }
            }
        }
        .presentationDetents([.medium, .large])
    }

    private func performAction(index: Int, newState: CardState, label: String, uid: String) {
        withAnimation(.easeInOut(duration: 0.2)) {
            states[index] = newState
            lastActionIndex = index
            undoMessage = "\(label) · \(uid)"
        }
        undoTask?.cancel()
        undoTask = Task {
            try? await Task.sleep(nanoseconds: 5_000_000_000)
            guard !Task.isCancelled else { return }
            await MainActor.run {
                withAnimation(.easeOut(duration: 0.2)) {
                    undoMessage = nil
                }
            }
        }
    }

    private func undoLast() {
        undoTask?.cancel()
        if let idx = lastActionIndex, idx < states.count {
            withAnimation(.easeInOut(duration: 0.2)) {
                states[idx] = .pending
                lastActionIndex = nil
                undoMessage = nil
            }
        }
    }

    private func resetAll() {
        undoTask?.cancel()
        withAnimation(.easeInOut(duration: 0.2)) {
            states = [.pending, .pending, .pending]
            lastActionIndex = nil
            undoMessage = nil
        }
    }
}
