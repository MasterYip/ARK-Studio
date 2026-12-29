// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
import ArkCore

/// 1:1 SwiftUI port of Android `QuickDispatchSheet.java` (matching `t0918_05_quick_dispatch_sheet.png`):
/// - Top bar: `#Project ▾` pill + `问 ARK 助手` chip + `×` close button.
/// - Type selector pills (`想法` / `任务` / `问题`) + `全部研究线 ▾` chip.
/// - Title TextField (blue focus border) + multiline optional instructions for Agent.
/// - Horizontal `"派发到"` session target rail (`AlphaRunner` / `新建会话` / `仅保存`) + status caption.
/// - Full-width Zhihu-blue `"创建并派发"` primary action button.
public struct QuickDispatchSheet: View {
    @ObservedObject var store: WorkspaceStore
    @ObservedObject var prefs: ArkAppPreferences
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme

    @State private var selectedProjectId: String = ""
    @State private var selectedType: String = "idea"
    @State private var selectedBranch: String = ""
    @State private var titleText: String = ""
    @State private var instructionsText: String = ""
    @State private var selectedTargetId: String = ""
    @State private var isSubmitting = false
    @State private var showAssistant = false
    @State private var errorText: String?

    public init(store: WorkspaceStore, prefs: ArkAppPreferences) {
        self.store = store
        self.prefs = prefs
    }

    private var targets: [TaskHandoffTarget] {
        var list: [TaskHandoffTarget] = store.sessions.prefix(6).map { s in
            TaskHandoffTarget(
                id: s.id,
                kind: .existingSession,
                title: s.title,
                subtitle: s.platform.isEmpty ? s.status : s.platform,
                sessionId: s.id,
                isRunning: s.isRunning
            )
        }
        list.append(TaskHandoffTarget(
            id: "__new_default__",
            kind: .newDefaultSession,
            title: NSLocalizedString("dispatch_new_session", comment: ""),
            subtitle: "",
            sessionId: ""
        ))
        list.append(TaskHandoffTarget(
            id: "__save_only__",
            kind: .saveOnly,
            title: NSLocalizedString("dispatch_save_only", comment: ""),
            subtitle: "",
            sessionId: ""
        ))
        return list
    }

    private var activeTarget: TaskHandoffTarget? {
        targets.first(where: { $0.id == selectedTargetId }) ?? targets.first
    }

    private var activeProjectName: String {
        let pid = selectedProjectId.isEmpty ? store.effectiveProjectId : selectedProjectId
        return store.board.projects.first(where: { $0.id == pid })?.name ?? store.effectiveProjectName
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        VStack(spacing: 0) {
            // Top bar: #Project ▾ | Ask ARK Assistant | ×
            HStack(spacing: 8) {
                Menu {
                    ForEach(store.board.projects) { proj in
                        Button("#\(proj.name)") {
                            selectedProjectId = proj.id
                        }
                    }
                } label: {
                    HStack(spacing: 4) {
                        Text("#\(activeProjectName)")
                            .font(.system(size: 13.5, weight: .semibold))
                            .foregroundStyle(p.title)
                        Image(systemName: "chevron.down")
                            .font(.system(size: 10, weight: .semibold))
                            .foregroundStyle(p.muted)
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 7)
                    .background(p.pillBg)
                    .clipShape(Capsule())
                }

                Spacer()

                Button {
                    showAssistant = true
                } label: {
                    HStack(spacing: 5) {
                        Image(systemName: "bubble.left.and.text.bubble.right")
                            .font(.system(size: 12.5))
                            .foregroundStyle(p.blue)
                        Text(NSLocalizedString("dispatch_ask_assistant", comment: ""))
                            .font(.system(size: 13, weight: .medium))
                            .foregroundStyle(p.title)
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 7)
                    .background(p.pillBg)
                    .clipShape(Capsule())
                }
                .buttonStyle(.plain)

                Button {
                    dismiss()
                } label: {
                    Image(systemName: "xmark")
                        .font(.system(size: 13, weight: .semibold))
                        .foregroundStyle(p.muted)
                        .frame(width: 30, height: 30)
                        .background(p.pillBg)
                        .clipShape(Circle())
                }
                .buttonStyle(.plain)
            }
            .padding(.horizontal, 16)
            .padding(.top, 14)
            .padding(.bottom, 10)

            ArkHairline()

            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    // Unit type pills + Research line dropdown
                    HStack(spacing: 8) {
                        typePill("idea", label: NSLocalizedString("unit_type_idea", comment: ""), palette: p)
                        typePill("task", label: NSLocalizedString("unit_type_task", comment: ""), palette: p)
                        typePill("question", label: NSLocalizedString("unit_type_question", comment: ""), palette: p)
                        Spacer(minLength: 4)
                        Menu {
                            Button(NSLocalizedString("simple_map_all_lines", comment: "")) {
                                selectedBranch = ""
                            }
                            ForEach(store.branches, id: \.self) { b in
                                Button(b.replacingOccurrences(of: "branch:", with: "")) {
                                    selectedBranch = b
                                }
                            }
                        } label: {
                            HStack(spacing: 4) {
                                Text(selectedBranch.isEmpty
                                     ? NSLocalizedString("simple_map_all_lines", comment: "")
                                     : selectedBranch.replacingOccurrences(of: "branch:", with: ""))
                                    .font(.system(size: 12.5, weight: .medium))
                                    .foregroundStyle(selectedBranch.isEmpty ? p.muted : p.blue)
                                    .lineLimit(1)
                                Image(systemName: "chevron.down")
                                    .font(.system(size: 9.5, weight: .semibold))
                                    .foregroundStyle(selectedBranch.isEmpty ? p.muted : p.blue)
                            }
                            .padding(.horizontal, 11)
                            .padding(.vertical, 6)
                            .background(selectedBranch.isEmpty ? p.pillBg : p.blueSoft)
                            .clipShape(Capsule())
                        }
                    }

                    // Title input
                    TextField(NSLocalizedString("dispatch_title_placeholder", comment: ""), text: $titleText)
                        .font(.system(size: 15.5))
                        .padding(.horizontal, 12)
                        .padding(.vertical, 11)
                        .background(p.surface)
                        .clipShape(RoundedRectangle(cornerRadius: 10))
                        .overlay(
                            RoundedRectangle(cornerRadius: 10)
                                .stroke(p.brandBlue, lineWidth: 1.4)
                        )

                    // Multiline instructions input
                    ZStack(alignment: .topLeading) {
                        if instructionsText.isEmpty {
                            Text(NSLocalizedString("dispatch_body_placeholder", comment: ""))
                                .font(.system(size: 14.5))
                                .foregroundStyle(p.muted)
                                .padding(.horizontal, 13)
                                .padding(.vertical, 12)
                        }
                        TextEditor(text: $instructionsText)
                            .font(.system(size: 14.5))
                            .frame(minHeight: 84, maxHeight: 130)
                            .padding(.horizontal, 8)
                            .padding(.vertical, 6)
                            .scrollContentBackground(.hidden)
                    }
                    .background(p.surface)
                    .clipShape(RoundedRectangle(cornerRadius: 10))
                    .overlay(
                        RoundedRectangle(cornerRadius: 10)
                            .stroke(p.border, lineWidth: 1)
                    )

                    // Dispatch target rail
                    Text(NSLocalizedString("dispatch_to_label", comment: ""))
                        .font(.system(size: 13, weight: .medium))
                        .foregroundStyle(p.muted)
                        .padding(.top, 2)

                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 8) {
                            ForEach(targets) { target in
                                let selected = (activeTarget?.id == target.id)
                                Button {
                                    selectedTargetId = target.id
                                } label: {
                                    VStack(alignment: .leading, spacing: 3) {
                                        HStack(spacing: 5) {
                                            if target.kind == .existingSession {
                                                Circle()
                                                    .fill(target.isRunning ? p.brandBlue : p.muted)
                                                    .frame(width: 6, height: 6)
                                            }
                                            Text(target.title)
                                                .font(.system(size: 13.5, weight: .semibold))
                                                .foregroundStyle(selected ? p.blue : p.title)
                                                .lineLimit(1)
                                        }
                                        if !target.subtitle.isEmpty {
                                            Text(target.subtitle)
                                                .font(.system(size: 11.5))
                                                .foregroundStyle(selected ? p.blue.opacity(0.85) : p.muted)
                                                .lineLimit(1)
                                        }
                                    }
                                    .padding(.horizontal, 12)
                                    .padding(.vertical, 9)
                                    .background(selected ? p.blueSoft : p.pillBg)
                                    .clipShape(RoundedRectangle(cornerRadius: 12))
                                    .overlay(
                                        RoundedRectangle(cornerRadius: 12)
                                            .stroke(selected ? p.brandBlue : Color.clear, lineWidth: 1.2)
                                    )
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }

                    Text(dispatchHintText)
                        .font(.system(size: 12.5))
                        .foregroundStyle(p.muted)

                    if let errorText {
                        Text(errorText)
                            .font(.system(size: 12.5))
                            .foregroundStyle(p.roleBase(.error))
                    }
                }
                .padding(16)
            }

            ArkHairline()

            VStack {
                ArkPillButton(
                    isSubmitting
                        ? NSLocalizedString("dispatch_submitting", comment: "")
                        : NSLocalizedString("dispatch_submit_button", comment: ""),
                    foreground: .white,
                    background: titleText.trimmingCharacters(in: .whitespaces).isEmpty ? p.brandBlue.opacity(0.45) : p.brandBlue,
                    fontSize: 15,
                    bold: true,
                    height: 44
                ) {
                    submit()
                }
                .disabled(isSubmitting || titleText.trimmingCharacters(in: .whitespaces).isEmpty)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
            .background(p.chrome)
        }
        .background(p.surface.ignoresSafeArea())
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
        .onAppear {
            if selectedProjectId.isEmpty { selectedProjectId = store.effectiveProjectId }
            if selectedTargetId.isEmpty, let first = targets.first?.id { selectedTargetId = first }
        }
        .sheet(isPresented: $showAssistant) {
            NavigationStack {
                AssistantChatView(store: store)
            }
        }
    }

    private var dispatchHintText: String {
        switch activeTarget?.kind {
        case .existingSession:
            return NSLocalizedString("dispatch_hint_wake", comment: "")
        case .newDefaultSession:
            return NSLocalizedString("dispatch_hint_new", comment: "")
        default:
            return NSLocalizedString("dispatch_hint_save_only", comment: "")
        }
    }

    private func typePill(_ id: String, label: String, palette p: ArkPalette) -> some View {
        let selected = (selectedType == id)
        return Button {
            selectedType = id
        } label: {
            Text(label)
                .font(.system(size: 13.5, weight: selected ? .semibold : .medium))
                .foregroundStyle(selected ? .white : p.title)
                .padding(.horizontal, 14)
                .padding(.vertical, 6.5)
                .background(selected ? p.brandBlue : p.pillBg)
                .clipShape(Capsule())
        }
        .buttonStyle(.plain)
    }

    private func submit() {
        let title = titleText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !title.isEmpty else { return }
        isSubmitting = true
        errorText = nil
        let pid = selectedProjectId.isEmpty ? store.effectiveProjectId : selectedProjectId
        var tags = ["mobile"]
        if !selectedBranch.isEmpty {
            tags.append(selectedBranch.hasPrefix("branch:") ? selectedBranch : "branch:\(selectedBranch)")
        }
        let targetSessionId = activeTarget?.kind == .existingSession ? activeTarget?.sessionId : nil
        Task {
            defer { isSubmitting = false }
            do {
                let uid = try await store.client.createAndDispatch(
                    projectId: pid,
                    unitType: selectedType,
                    title: title,
                    body: instructionsText.trimmingCharacters(in: .whitespacesAndNewlines),
                    tags: tags,
                    sessionId: targetSessionId
                )
                store.showToast("\(NSLocalizedString("dispatch_created", comment: "")) · \(uid)")
                await store.refreshAll(prefs: prefs, fresh: true)
                dismiss()
            } catch {
                errorText = error.localizedDescription
            }
        }
    }
}
