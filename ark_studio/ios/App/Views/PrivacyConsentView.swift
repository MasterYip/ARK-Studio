// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
#if canImport(UIKit)
import UIKit
#endif
import ArkCore

/// First-launch Privacy Policy & Terms of Service consent gate aligned with `ArkDesignSystem`.
///
/// Apple App Review note: declining never force-quits the app (`exit(0)` violates
/// Guideline 2.1). Instead it presents a clear holding state with zero network
/// activity until the user reviews and agrees.
public struct PrivacyConsentView: View {
    @ObservedObject var coordinator: AppCoordinator
    @Environment(\.openURL) private var openURL
    @Environment(\.colorScheme) private var scheme
    @State private var declined = false

    public init(coordinator: AppCoordinator) {
        self.coordinator = coordinator
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        VStack(spacing: 0) {
            // Brand header matching Android MainActivity chrome
            HStack(spacing: 10) {
                ArkPrismLogo(size: 32)
                Text("ARK Studio")
                    .font(.system(size: 19, weight: .bold))
                    .foregroundStyle(p.title)
                Spacer()
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
            .background(p.chrome)

            ArkHairline()

            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    VStack(alignment: .leading, spacing: 8) {
                        Image(systemName: "checkmark.shield.fill")
                            .font(.system(size: 38))
                            .foregroundStyle(p.brandBlue)
                        Text(NSLocalizedString("privacy_consent_title", comment: ""))
                            .font(.system(size: 21, weight: .bold))
                            .foregroundStyle(p.title)
                    }
                    .padding(.top, 4)

                    if declined {
                        VStack(alignment: .leading, spacing: 14) {
                            Text(NSLocalizedString("privacy_consent_declined_body", comment: ""))
                                .font(.system(size: 15))
                                .foregroundStyle(p.muted)
                                .lineSpacing(4)
                            ArkPillButton(
                                NSLocalizedString("privacy_consent_review_again", comment: ""),
                                foreground: .white,
                                background: p.brandBlue,
                                height: 44
                            ) {
                                declined = false
                            }
                        }
                        .padding(16)
                        .background(p.surface)
                        .clipShape(RoundedRectangle(cornerRadius: 14))
                        .overlay(RoundedRectangle(cornerRadius: 14).stroke(p.border, lineWidth: 0.8))
                    } else {
                        Text(NSLocalizedString("privacy_consent_body", comment: ""))
                            .font(.system(size: 14.5))
                            .foregroundStyle(p.body)
                            .lineSpacing(4.5)
                            .padding(16)
                            .background(p.surface)
                            .clipShape(RoundedRectangle(cornerRadius: 14))
                            .overlay(RoundedRectangle(cornerRadius: 14).stroke(p.border, lineWidth: 0.8))

                        VStack(spacing: 0) {
                            Button {
                                openURL(coordinator.config.privacyPolicyUrl)
                            } label: {
                                HStack {
                                    Text(NSLocalizedString("privacy_consent_view_privacy", comment: ""))
                                        .font(.system(size: 14.5, weight: .medium))
                                        .foregroundStyle(p.blue)
                                    Spacer()
                                    Image(systemName: "arrow.up.right.square")
                                        .foregroundStyle(p.blue)
                                }
                                .padding(.vertical, 13)
                                .padding(.horizontal, 16)
                            }
                            .buttonStyle(.plain)

                            ArkHairline().padding(.leading, 16)

                            Button {
                                openURL(coordinator.config.termsOfServiceUrl)
                            } label: {
                                HStack {
                                    Text(NSLocalizedString("privacy_consent_view_terms", comment: ""))
                                        .font(.system(size: 14.5, weight: .medium))
                                        .foregroundStyle(p.blue)
                                    Spacer()
                                    Image(systemName: "arrow.up.right.square")
                                        .foregroundStyle(p.blue)
                                }
                                .padding(.vertical, 13)
                                .padding(.horizontal, 16)
                            }
                            .buttonStyle(.plain)
                        }
                        .background(p.surface)
                        .clipShape(RoundedRectangle(cornerRadius: 14))
                        .overlay(RoundedRectangle(cornerRadius: 14).stroke(p.border, lineWidth: 0.8))

                        VStack(spacing: 10) {
                            ArkPillButton(
                                NSLocalizedString("privacy_consent_agree", comment: ""),
                                foreground: .white,
                                background: p.brandBlue,
                                fontSize: 15,
                                bold: true,
                                height: 46
                            ) {
                                coordinator.acceptPrivacyConsent()
                            }

                            ArkPillButton(
                                NSLocalizedString("privacy_consent_decline", comment: ""),
                                foreground: p.muted,
                                background: p.pillBg,
                                fontSize: 14.5,
                                bold: false,
                                height: 42
                            ) {
                                declined = true
                            }
                        }
                        .padding(.top, 4)
                    }
                }
                .padding(16)
            }
            .background(p.canvas)
        }
        .background(p.canvas.ignoresSafeArea())
    }
}
