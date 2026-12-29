// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
#if canImport(UIKit)
import UIKit
#endif
import ArkCore

/// 1:1 SwiftUI port of Android `AppSettingsActivity.java`:
/// 48pt top chrome bar + grouped 14pt surface card with inline segmented pills for Experience Mode,
/// Appearance & Theme picker, Font Size picker, Language info, and About & Legal compliance screen.
public struct AppSettingsView: View {
    @ObservedObject var coordinator: AppCoordinator
    @ObservedObject var prefs: ArkAppPreferences
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme

    @State private var showAbout = false
    @State private var showThemeDialog = false
    @State private var showFontDialog = false

    public init(coordinator: AppCoordinator, prefs: ArkAppPreferences) {
        self.coordinator = coordinator
        self.prefs = prefs
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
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

                Text(NSLocalizedString("app_settings", comment: ""))
                    .font(.system(size: 16.5, weight: .bold))
                    .foregroundStyle(p.title)
                Spacer()
            }
            .padding(.horizontal, 6)
            .frame(height: 48)
            .background(p.chrome)

            ArkHairline()

            ScrollView {
                VStack(spacing: 14) {
                    VStack(spacing: 0) {
                        // 1. Experience Mode (Default / Web inline segmented pill)
                        HStack(spacing: 12) {
                            Text(NSLocalizedString("ui_mode_label", comment: ""))
                                .font(.system(size: 15, weight: .medium))
                                .foregroundStyle(p.title)
                            Spacer()
                            HStack(spacing: 2) {
                                segmentPill(
                                    NSLocalizedString("ui_mode_default", comment: ""),
                                    selected: prefs.experienceMode == .default,
                                    palette: p
                                ) {
                                    prefs.experienceMode = .default
                                }
                                segmentPill(
                                    NSLocalizedString("ui_mode_web", comment: ""),
                                    selected: prefs.experienceMode == .web,
                                    palette: p
                                ) {
                                    prefs.experienceMode = .web
                                }
                            }
                            .padding(3)
                            .background(p.pillBg)
                            .clipShape(Capsule())
                        }
                        .padding(.vertical, 13)

                        ArkHairline()

                        // 2. Appearance & Theme
                        navRow(
                            title: NSLocalizedString("simple_me_appearance", comment: ""),
                            value: themeLabel(prefs.appearance),
                            palette: p
                        ) {
                            showThemeDialog = true
                        }

                        ArkHairline()

                        // 3. Font Size
                        navRow(
                            title: NSLocalizedString("font_size_label", comment: ""),
                            value: fontLabel(prefs.fontSize),
                            palette: p
                        ) {
                            showFontDialog = true
                        }

                        ArkHairline()

                        // 4. Language (system per-app settings)
                        navRow(
                            title: NSLocalizedString("language", comment: ""),
                            value: currentLanguageLabel,
                            palette: p
                        ) {
                            #if os(iOS)
                            if let url = URL(string: UIApplication.openSettingsURLString) {
                                UIApplication.shared.open(url)
                            }
                            #endif
                        }

                        ArkHairline()

                        // 5. About & Legal (Compliance)
                        navRow(
                            title: NSLocalizedString("about_title", comment: ""),
                            value: String(format: NSLocalizedString("version_short", comment: ""), coordinator.config.marketingVersion),
                            palette: p
                        ) {
                            showAbout = true
                        }
                    }
                    .padding(.horizontal, 14)
                    .background(p.surface)
                    .clipShape(RoundedRectangle(cornerRadius: 14))
                    .overlay(RoundedRectangle(cornerRadius: 14).stroke(p.border, lineWidth: 0.8))

                    Text(
                        String(
                            format: NSLocalizedString("version_line_ios", comment: ""),
                            coordinator.config.marketingVersion,
                            coordinator.config.buildNumber
                        )
                    )
                    .font(.system(size: 11.5))
                    .foregroundStyle(p.muted)
                    .padding(.top, 4)
                }
                .padding(.horizontal, 12)
                .padding(.top, 12)
                .padding(.bottom, 24)
            }
            .background(p.canvas)
        }
        .background(p.canvas.ignoresSafeArea())
        .confirmationDialog(
            NSLocalizedString("simple_me_appearance", comment: ""),
            isPresented: $showThemeDialog,
            titleVisibility: .visible
        ) {
            Button(NSLocalizedString("language_follow_system", comment: "")) { prefs.appearance = .system }
            Button(NSLocalizedString("prefs_light", comment: "")) { prefs.appearance = .light }
            Button(NSLocalizedString("prefs_dark", comment: "")) { prefs.appearance = .dark }
            Button(NSLocalizedString("action_cancel", comment: ""), role: .cancel) {}
        }
        .confirmationDialog(
            NSLocalizedString("font_size_label", comment: ""),
            isPresented: $showFontDialog,
            titleVisibility: .visible
        ) {
            Button(NSLocalizedString("font_size_compact", comment: "")) { prefs.fontSize = .compact }
            Button(NSLocalizedString("font_size_small", comment: "")) { prefs.fontSize = .small }
            Button(NSLocalizedString("font_size_normal", comment: "")) { prefs.fontSize = .normal }
            Button(NSLocalizedString("font_size_large", comment: "")) { prefs.fontSize = .large }
            Button(NSLocalizedString("action_cancel", comment: ""), role: .cancel) {}
        }
        .sheet(isPresented: $showAbout) {
            AboutComplianceView(coordinator: coordinator)
        }
    }

    private func segmentPill(_ label: String, selected: Bool, palette p: ArkPalette, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(label)
                .font(.system(size: 13, weight: selected ? .semibold : .regular))
                .foregroundStyle(selected ? .white : p.muted)
                .padding(.horizontal, 13)
                .padding(.vertical, 6)
                .background(selected ? p.brandBlue : Color.clear)
                .clipShape(Capsule())
        }
        .buttonStyle(.plain)
    }

    private func navRow(title: String, value: String, palette p: ArkPalette, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 10) {
                Text(title)
                    .font(.system(size: 15, weight: .medium))
                    .foregroundStyle(p.title)
                Spacer()
                Text(value)
                    .font(.system(size: 13.5))
                    .foregroundStyle(p.muted)
                    .lineLimit(1)
                Image(systemName: "chevron.right")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(p.muted.opacity(0.75))
            }
            .padding(.vertical, 14)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private var currentLanguageLabel: String {
        let code = Locale.preferredLanguages.first?.lowercased() ?? "en"
        if code.hasPrefix("zh") { return "简体中文" }
        return "English"
    }

    private func themeLabel(_ mode: AppearanceMode) -> String {
        switch mode {
        case .system: return NSLocalizedString("language_follow_system", comment: "")
        case .light: return NSLocalizedString("prefs_light", comment: "")
        case .dark: return NSLocalizedString("prefs_dark", comment: "")
        }
    }

    private func fontLabel(_ size: FontSizePreset) -> String {
        switch size {
        case .compact: return NSLocalizedString("font_size_compact", comment: "")
        case .small: return NSLocalizedString("font_size_small", comment: "")
        case .normal: return NSLocalizedString("font_size_normal", comment: "")
        case .large: return NSLocalizedString("font_size_large", comment: "")
        }
    }
}
