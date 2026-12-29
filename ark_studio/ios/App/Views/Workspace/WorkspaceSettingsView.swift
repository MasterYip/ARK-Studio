// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
import ArkCore

/// Workspace Settings screen aligned 1:1 with Android `WorkspaceSettingsActivity` /
/// `SettingsAppearanceSection.java` (`t1059_05a_workspace_settings_display_row.png` &
/// `t1059_05_token_curve_dialog.png`):
/// - Clean top chrome bar (`< 设置`), horizontal category pill tabs (`外观与显示`, `图谱`, `通知`, `切换工作台`).
/// - Section header (`个人 · host`, bold category title, subtitle).
/// - Rounded white `显示与阅读` card with 2-line clickable chevron rows (`主题`, `语言`, `使用模式`,
///   `动态页布局`, `Token 曲线`) and Material-style checkboxes (`高对比度文字与边框`, `深色模式柔和配色`).
/// - In-place modal `TokenCurveSettingsDialog` with 5 discrete pill rows + checkbox + Reset/Cancel/Save.
public struct WorkspaceSettingsView: View {
    public enum Category: String, CaseIterable, Identifiable {
        case appearance
        case graph
        case notifications
        case switchWorkspace

        public var id: String { rawValue }
    }

    @ObservedObject var store: WorkspaceStore
    @ObservedObject var prefs: ArkAppPreferences
    public let openTokenCurveInitially: Bool
    public let onOpenWeb: () -> Void
    public let onOpenAppSettings: () -> Void

    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme

    @State private var selectedCategory: Category = .appearance
    @State private var showTokenCurveDialog: Bool

    public init(
        store: WorkspaceStore,
        prefs: ArkAppPreferences,
        openTokenCurveInitially: Bool = false,
        onOpenWeb: @escaping () -> Void,
        onOpenAppSettings: @escaping () -> Void
    ) {
        self.store = store
        self.prefs = prefs
        self.openTokenCurveInitially = openTokenCurveInitially
        self.onOpenWeb = onOpenWeb
        self.onOpenAppSettings = onOpenAppSettings
        self._showTokenCurveDialog = State(initialValue: openTokenCurveInitially)
    }

    private var isChineseLocale: Bool {
        Locale.preferredLanguages.first?.lowercased().hasPrefix("zh") == true
    }

    private var compactHost: String {
        if let url = URL(string: store.server.serverUrl), let host = url.host {
            if let port = url.port { return "\(host):\(port)" }
            return host
        }
        return store.server.serverUrl
            .replacingOccurrences(of: "https://", with: "")
            .replacingOccurrences(of: "http://", with: "")
            .trimmingCharacters(in: CharacterSet(charactersIn: "/"))
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        ZStack {
            VStack(spacing: 0) {
                // 1. Clean Top Bar (`< 设置`) matching Android WorkspaceSettingsActivity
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

                    Text(NSLocalizedString("ws_title_short", comment: ""))
                        .font(.system(size: 19, weight: .bold))
                        .foregroundStyle(p.title)

                    Spacer()
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 8)
                .background(p.chrome)

                ArkHairline()

                // 2. Horizontal Category Pill Tabs (`外观与显示` | `图谱` | `通知` | `切换工作台`)
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 8) {
                        ForEach(Category.allCases) { cat in
                            let active = (selectedCategory == cat)
                            Button {
                                selectedCategory = cat
                            } label: {
                                Text(categoryTitle(cat))
                                    .font(.system(size: 14, weight: active ? .semibold : .regular))
                                    .foregroundStyle(active ? p.title : p.body)
                                    .padding(.horizontal, 14)
                                    .padding(.vertical, 8)
                                    .background(p.surface)
                                    .clipShape(RoundedRectangle(cornerRadius: 10))
                                    .overlay(
                                        RoundedRectangle(cornerRadius: 10)
                                            .stroke(active ? p.brandBlue : p.hairline, lineWidth: active ? 1.4 : 1)
                                    )
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 10)
                }
                .background(p.canvas)

                // 3. Scrollable Settings Content
                ScrollView {
                    VStack(alignment: .leading, spacing: 14) {
                        // Section Heading Block
                        VStack(alignment: .leading, spacing: 4) {
                            Text("\(NSLocalizedString("ws_personal_scope", comment: "")) · \(compactHost)")
                                .font(.system(size: 13))
                                .foregroundStyle(p.muted)
                            Text(categoryTitle(selectedCategory))
                                .font(.system(size: 24, weight: .bold))
                                .foregroundStyle(p.title)
                            Text(categorySubtitle(selectedCategory))
                                .font(.system(size: 14))
                                .foregroundStyle(p.muted)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                        .padding(.horizontal, 4)

                        ArkHairline()

                        switch selectedCategory {
                        case .appearance:
                            appearanceDisplayCard(palette: p)
                        case .graph, .notifications, .switchWorkspace:
                            workspaceFallbackCard(palette: p)
                        }
                    }
                    .padding(.horizontal, 12)
                    .padding(.bottom, 28)
                }
                .background(p.canvas)
            }
            .background(p.canvas.ignoresSafeArea())

            // 4. Android-Exact Modal Dialog Overlay for Token Curve 6-Parameter Settings (T-1059 / T-1072)
            if showTokenCurveDialog {
                Color.black.opacity(0.42)
                    .ignoresSafeArea()
                    .onTapGesture {
                        showTokenCurveDialog = false
                    }

                TokenCurveSettingsDialog(
                    store: store,
                    prefs: prefs,
                    onClose: { showTokenCurveDialog = false }
                )
                .padding(.horizontal, 16)
                .transition(.scale(scale: 0.96).combined(with: .opacity))
            }
        }
        .animation(.easeOut(duration: 0.16), value: showTokenCurveDialog)
    }

    // MARK: - Appearance › Display & Reading Card (1:1 SettingsAppearanceSection.java)

    private func appearanceDisplayCard(palette p: ArkPalette) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            VStack(alignment: .leading, spacing: 4) {
                Text(NSLocalizedString("ws_section_display_reading", comment: ""))
                    .font(.system(size: 17.5, weight: .bold))
                    .foregroundStyle(p.title)
                Text(NSLocalizedString("ws_appearance_desc", comment: ""))
                    .font(.system(size: 13.5))
                    .foregroundStyle(p.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(.horizontal, 16)
            .padding(.top, 16)
            .padding(.bottom, 10)

            // Row 1: Theme (`主题`)
            Menu {
                Button(NSLocalizedString("language_follow_system", comment: "")) { prefs.appearance = .system }
                Button(NSLocalizedString("prefs_light", comment: "")) { prefs.appearance = .light }
                Button(NSLocalizedString("prefs_dark", comment: "")) { prefs.appearance = .dark }
            } label: {
                twoLineSelectRow(
                    title: NSLocalizedString("ws_theme_row", comment: ""),
                    value: appearanceLabel(prefs.appearance),
                    palette: p
                )
            }

            ArkHairline().padding(.horizontal, 16)

            // Row 2: Language (`语言`)
            twoLineSelectRow(
                title: NSLocalizedString("language", comment: ""),
                value: NSLocalizedString("language_follow_system", comment: ""),
                palette: p
            )

            ArkHairline().padding(.horizontal, 16)

            // Row 3: Experience Mode (`使用模式`)
            Menu {
                Button(NSLocalizedString("ui_mode_default", comment: "")) { prefs.experienceMode = .default }
                Button(NSLocalizedString("ui_mode_advanced", comment: "")) { prefs.experienceMode = .advanced }
                Button(NSLocalizedString("ui_mode_web", comment: "")) { prefs.experienceMode = .web }
            } label: {
                twoLineSelectRow(
                    title: NSLocalizedString("ui_mode_label", comment: ""),
                    value: experienceModeLabel(prefs.experienceMode),
                    palette: p
                )
            }

            ArkHairline().padding(.horizontal, 16)

            // Row 4: Feed Layout (`动态页布局`)
            Menu {
                Button(NSLocalizedString("ws_layout_zhihu_full", comment: "")) { prefs.feedLayout = .zhihu }
                Button(NSLocalizedString("ws_layout_waterfall_full", comment: "")) { prefs.feedLayout = .waterfall }
            } label: {
                twoLineSelectRow(
                    title: NSLocalizedString("ui_mode_feed_layout", comment: ""),
                    value: feedLayoutFullLabel(prefs.feedLayout),
                    palette: p
                )
            }

            ArkHairline().padding(.horizontal, 16)

            // Row 5: Token Curve (`Token 曲线` — T-1072 canonical host)
            Button {
                showTokenCurveDialog = true
            } label: {
                twoLineSelectRow(
                    title: NSLocalizedString("ws_token_curve_row_title", comment: ""),
                    value: prefs.curvePrefs.summary(isChinese: isChineseLocale),
                    palette: p
                )
            }
            .buttonStyle(.plain)

            ArkHairline().padding(.horizontal, 16)

            // Checkboxes matching Android SettingsAppearanceSection
            VStack(spacing: 14) {
                ArkCheckboxRow(NSLocalizedString("ws_high_contrast", comment: ""), isOn: $prefs.highContrast)
                ArkCheckboxRow(NSLocalizedString("ws_soft_dark", comment: ""), isOn: $prefs.softDark)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 14)
        }
        .background(p.surface)
        .clipShape(RoundedRectangle(cornerRadius: 16))
        .overlay(RoundedRectangle(cornerRadius: 16).stroke(p.hairline, lineWidth: 1))
    }

    private func twoLineSelectRow(title: String, value: String, palette p: ArkPalette) -> some View {
        HStack(spacing: 10) {
            VStack(alignment: .leading, spacing: 3) {
                Text(title)
                    .font(.system(size: 16, weight: .regular))
                    .foregroundStyle(p.title)
                Text(value)
                    .font(.system(size: 13.5))
                    .foregroundStyle(p.muted)
                    .lineLimit(1)
            }
            Spacer()
            Image(systemName: "chevron.right")
                .font(.system(size: 12.5, weight: .semibold))
                .foregroundStyle(p.muted)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
        .contentShape(Rectangle())
    }

    private func workspaceFallbackCard(palette p: ArkPalette) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(NSLocalizedString("ws_token_curve_sync_footer", comment: ""))
                .font(.system(size: 13.5))
                .foregroundStyle(p.muted)

            ArkPillButton(
                NSLocalizedString("ws_open_full_web_settings", comment: ""),
                systemImage: "globe",
                foreground: .white,
                background: p.brandBlue,
                height: 42
            ) {
                dismiss()
                onOpenWeb()
            }

            ArkPillButton(
                NSLocalizedString("app_settings", comment: ""),
                systemImage: "gearshape",
                foreground: p.title,
                background: p.pillBg,
                height: 40
            ) {
                dismiss()
                onOpenAppSettings()
            }
        }
        .padding(16)
        .background(p.surface)
        .clipShape(RoundedRectangle(cornerRadius: 16))
        .overlay(RoundedRectangle(cornerRadius: 16).stroke(p.hairline, lineWidth: 1))
    }

    private func categoryTitle(_ c: Category) -> String {
        switch c {
        case .appearance: return NSLocalizedString("ws_cat_appearance", comment: "")
        case .graph: return NSLocalizedString("ws_cat_graph", comment: "")
        case .notifications: return NSLocalizedString("ws_cat_notifications", comment: "")
        case .switchWorkspace: return NSLocalizedString("ws_cat_switch", comment: "")
        }
    }

    private func categorySubtitle(_ c: Category) -> String {
        switch c {
        case .appearance: return NSLocalizedString("ws_appearance_desc", comment: "")
        default: return NSLocalizedString("ws_token_curve_sync_footer", comment: "")
        }
    }

    private func appearanceLabel(_ mode: AppearanceMode) -> String {
        switch mode {
        case .system: return NSLocalizedString("language_follow_system", comment: "")
        case .light: return NSLocalizedString("prefs_light", comment: "")
        case .dark: return NSLocalizedString("prefs_dark", comment: "")
        }
    }

    private func experienceModeLabel(_ mode: ExperienceMode) -> String {
        switch mode {
        case .default: return NSLocalizedString("ui_mode_default", comment: "")
        case .advanced: return NSLocalizedString("ui_mode_advanced", comment: "")
        case .web: return NSLocalizedString("ui_mode_web", comment: "")
        }
    }

    private func feedLayoutFullLabel(_ mode: FeedLayoutMode) -> String {
        switch mode {
        case .zhihu: return NSLocalizedString("ws_layout_zhihu_full", comment: "")
        case .waterfall: return NSLocalizedString("ws_layout_waterfall_full", comment: "")
        }
    }
}

// MARK: - 6-Parameter Account-Synced Token Curve Settings Dialog (1:1 Android t1059_05_token_curve_dialog.png)

public struct TokenCurveSettingsDialog: View {
    @ObservedObject var store: WorkspaceStore
    @ObservedObject var prefs: ArkAppPreferences
    public let onClose: () -> Void

    @Environment(\.colorScheme) private var scheme

    @State private var smoothing: Double
    @State private var yScale: TokenCurveScale.YScale
    @State private var curveStyle: TokenCurveScale.CurveStyle
    @State private var showTotal: Bool
    @State private var maxLines: Int
    @State private var defaultWindow: String
    @State private var isSaving = false
    @State private var errorText: String?

    private static let smoothingChoices: [Double] = [0.0, 0.25, 0.5, 0.7, 0.85]
    private static let maxLinesChoices: [Int] = [4, 6, 8, 10, 12]

    public init(store: WorkspaceStore, prefs: ArkAppPreferences, onClose: @escaping () -> Void) {
        self.store = store
        self.prefs = prefs
        self.onClose = onClose
        let cur = prefs.curvePrefs
        self._smoothing = State(initialValue: cur.smoothing)
        self._yScale = State(initialValue: cur.yScale)
        self._curveStyle = State(initialValue: cur.curveStyle)
        self._showTotal = State(initialValue: cur.showTotal)
        self._maxLines = State(initialValue: cur.maxLines)
        self._defaultWindow = State(initialValue: cur.defaultWindow)
    }

    private var draftPrefs: TokenCurveScale.CurvePrefs {
        TokenCurveScale.CurvePrefs(
            smoothing: smoothing,
            yScale: yScale,
            curveStyle: curveStyle,
            showTotal: showTotal,
            maxLines: maxLines,
            defaultWindow: defaultWindow
        )
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        VStack(alignment: .leading, spacing: 0) {
            // Dialog Title Header
            HStack {
                Text(NSLocalizedString("token_curve_dialog_title", comment: ""))
                    .font(.system(size: 19, weight: .bold))
                    .foregroundStyle(p.title)
                Spacer()
                Button(action: onClose) {
                    Image(systemName: "xmark")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(p.muted)
                        .frame(width: 30, height: 30)
                }
                .buttonStyle(.plain)
            }
            .padding(.horizontal, 18)
            .padding(.vertical, 14)

            ArkHairline()

            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    // 1. Smoothing (EMA): 关 | 0.25 | 0.5 | 0.7 | 0.85
                    dialogSection(NSLocalizedString("token_curve_smoothing", comment: ""), palette: p) {
                        HStack(spacing: 6) {
                            ForEach(Self.smoothingChoices, id: \.self) { val in
                                let label = val == 0 ? NSLocalizedString("token_curve_off", comment: "") : String(format: "%g", val)
                                let selected = abs(smoothing - val) < 0.03
                                choicePill(label, selected: selected, palette: p) {
                                    smoothing = val
                                }
                            }
                        }
                    }

                    // 2. Y-Axis Scale: 线性 | 平方根 | 对数
                    dialogSection(NSLocalizedString("token_curve_y_scale", comment: ""), palette: p) {
                        HStack(spacing: 6) {
                            choicePill(NSLocalizedString("token_curve_scale_linear", comment: ""), selected: yScale == .linear, palette: p) { yScale = .linear }
                            choicePill(NSLocalizedString("token_curve_scale_sqrt", comment: ""), selected: yScale == .sqrt, palette: p) { yScale = .sqrt }
                            choicePill(NSLocalizedString("token_curve_scale_log", comment: ""), selected: yScale == .log, palette: p) { yScale = .log }
                        }
                    }

                    // 3. Curve Style: 平滑曲线 | 折线
                    dialogSection(NSLocalizedString("token_curve_style", comment: ""), palette: p) {
                        HStack(spacing: 8) {
                            choicePill(NSLocalizedString("token_curve_style_monotone", comment: ""), selected: curveStyle == .monotone, palette: p) { curveStyle = .monotone }
                            choicePill(NSLocalizedString("token_curve_style_linear", comment: ""), selected: curveStyle == .linear, palette: p) { curveStyle = .linear }
                        }
                    }

                    // 4. Max Lines: 4 | 6 | 8 | 10 | 12
                    dialogSection(NSLocalizedString("token_curve_max_lines", comment: ""), palette: p) {
                        HStack(spacing: 6) {
                            ForEach(Self.maxLinesChoices, id: \.self) { count in
                                choicePill("\(count)", selected: maxLines == count, palette: p) {
                                    maxLines = count
                                }
                            }
                        }
                    }

                    // 5. Default Time Window: 6h | 24h | 3d | 7d
                    dialogSection(NSLocalizedString("token_curve_default_window", comment: ""), palette: p) {
                        HStack(spacing: 6) {
                            ForEach(TokenCurveScale.mobileScopes, id: \.self) { scope in
                                choicePill(scope, selected: defaultWindow == scope, palette: p) {
                                    defaultWindow = scope
                                }
                            }
                        }
                    }

                    // 6. Show Total Dashed Line Checkbox
                    ArkCheckboxRow(NSLocalizedString("token_curve_show_total", comment: ""), isOn: $showTotal)
                        .padding(.top, 2)

                    if let errorText {
                        Text(errorText)
                            .font(.system(size: 12.5))
                            .foregroundStyle(p.roleBase(.error))
                    }
                }
                .padding(.horizontal, 18)
                .padding(.vertical, 14)
            }
            .frame(maxHeight: 450)

            ArkHairline()

            // Footer Row: [恢复默认]       [取消] [保存]
            HStack(spacing: 8) {
                Button {
                    Task { await resetToDefault() }
                } label: {
                    Text(NSLocalizedString("token_curve_reset_default", comment: ""))
                        .font(.system(size: 14, weight: .medium))
                        .foregroundStyle(p.muted)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 9)
                        .background(p.surface)
                        .clipShape(RoundedRectangle(cornerRadius: 10))
                        .overlay(RoundedRectangle(cornerRadius: 10).stroke(p.border, lineWidth: 1))
                }
                .buttonStyle(.plain)
                .disabled(isSaving)

                Spacer()

                Button(action: onClose) {
                    Text(NSLocalizedString("action_cancel", comment: ""))
                        .font(.system(size: 14, weight: .medium))
                        .foregroundStyle(p.muted)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 9)
                        .background(p.surface)
                        .clipShape(RoundedRectangle(cornerRadius: 10))
                        .overlay(RoundedRectangle(cornerRadius: 10).stroke(p.border, lineWidth: 1))
                }
                .buttonStyle(.plain)
                .disabled(isSaving)

                Button {
                    Task { await save() }
                } label: {
                    Text(NSLocalizedString("action_save", comment: ""))
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(Color.white)
                        .padding(.horizontal, 16)
                        .padding(.vertical, 9)
                        .background(p.brandBlue)
                        .clipShape(RoundedRectangle(cornerRadius: 10))
                }
                .buttonStyle(.plain)
                .disabled(isSaving)
            }
            .padding(.horizontal, 18)
            .padding(.vertical, 12)
        }
        .background(p.surface)
        .clipShape(RoundedRectangle(cornerRadius: 18))
        .overlay(RoundedRectangle(cornerRadius: 18).stroke(p.hairline, lineWidth: 1))
        .shadow(color: .black.opacity(scheme == .dark ? 0.45 : 0.18), radius: 18, y: 6)
    }

    private func dialogSection<Content: View>(
        _ title: String,
        palette p: ArkPalette,
        @ViewBuilder content: () -> Content
    ) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            Text(title)
                .font(.system(size: 13.5, weight: .semibold))
                .foregroundStyle(p.muted)
            content()
        }
    }

    private func choicePill(_ title: String, selected: Bool, palette p: ArkPalette, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(title)
                .font(.system(size: 14, weight: selected ? .semibold : .regular))
                .foregroundStyle(selected ? p.blue : p.title)
                .lineLimit(1)
                .frame(maxWidth: .infinity)
                .padding(.vertical, 9)
                .background(selected ? p.blueSoft : p.nestedReplyBg)
                .clipShape(RoundedRectangle(cornerRadius: 10))
                .overlay(
                    RoundedRectangle(cornerRadius: 10)
                        .stroke(selected ? p.brandBlue : p.hairline, lineWidth: selected ? 1.2 : 0.8)
                )
        }
        .buttonStyle(.plain)
    }

    private func save() async {
        isSaving = true
        errorText = nil
        defer { isSaving = false }
        do {
            try await store.saveTokenCurvePrefs(draftPrefs, prefs: prefs)
            onClose()
        } catch {
            errorText = error.localizedDescription
        }
    }

    private func resetToDefault() async {
        isSaving = true
        errorText = nil
        defer { isSaving = false }
        do {
            try await store.saveTokenCurvePrefs(nil, prefs: prefs)
            let d = TokenCurveScale.CurvePrefs.default
            smoothing = d.smoothing
            yScale = d.yScale
            curveStyle = d.curveStyle
            showTotal = d.showTotal
            maxLines = d.maxLines
            defaultWindow = d.defaultWindow
            onClose()
        } catch {
            errorText = error.localizedDescription
        }
    }
}
