// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI

/// First-launch Privacy Policy & Terms of Service consent gate.
///
/// Apple App Review note: declining never force-quits the app (`exit(0)` violates
/// Guideline 2.1). Instead it presents a clear holding state with zero network
/// activity until the user reviews and agrees.
public struct PrivacyConsentView: View {
    @ObservedObject var coordinator: AppCoordinator
    @Environment(\.openURL) private var openURL
    @State private var declined = false

    public init(coordinator: AppCoordinator) {
        self.coordinator = coordinator
    }

    public var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 20) {
                    VStack(alignment: .leading, spacing: 8) {
                        Image(systemName: "hand.raised.shield.fill")
                            .font(.system(size: 40))
                            .foregroundStyle(Color.accentColor)
                        Text(NSLocalizedString("privacy_consent_title", comment: ""))
                            .font(.title2.bold())
                    }
                    .padding(.top, 8)

                    if declined {
                        VStack(alignment: .leading, spacing: 12) {
                            Text(NSLocalizedString("privacy_consent_declined_body", comment: ""))
                                .font(.body)
                                .foregroundStyle(.secondary)
                            Button {
                                declined = false
                            } label: {
                                Text(NSLocalizedString("privacy_consent_review_again", comment: ""))
                                    .frame(maxWidth: .infinity)
                            }
                            .buttonStyle(.borderedProminent)
                        }
                    } else {
                        Text(NSLocalizedString("privacy_consent_body", comment: ""))
                            .font(.body)
                            .lineSpacing(4)

                        VStack(alignment: .leading, spacing: 12) {
                            Button {
                                openURL(coordinator.config.privacyPolicyUrl)
                            } label: {
                                HStack {
                                    Text(NSLocalizedString("privacy_consent_view_privacy", comment: ""))
                                    Spacer()
                                    Image(systemName: "arrow.up.right.square")
                                }
                                .padding(.vertical, 4)
                            }

                            Divider()

                            Button {
                                openURL(coordinator.config.termsOfServiceUrl)
                            } label: {
                                HStack {
                                    Text(NSLocalizedString("privacy_consent_view_terms", comment: ""))
                                    Spacer()
                                    Image(systemName: "arrow.up.right.square")
                                }
                                .padding(.vertical, 4)
                            }
                        }
                        .padding()
                        .background(Color(.secondarySystemBackground))
                        .clipShape(RoundedRectangle(cornerRadius: 12))

                        VStack(spacing: 12) {
                            Button {
                                coordinator.acceptPrivacyConsent()
                            } label: {
                                Text(NSLocalizedString("privacy_consent_agree", comment: ""))
                                    .fontWeight(.semibold)
                                    .frame(maxWidth: .infinity)
                            }
                            .buttonStyle(.borderedProminent)
                            .controlSize(.large)

                            Button(role: .cancel) {
                                declined = true
                            } label: {
                                Text(NSLocalizedString("privacy_consent_decline", comment: ""))
                                    .frame(maxWidth: .infinity)
                            }
                            .buttonStyle(.bordered)
                        }
                        .padding(.top, 8)
                    }
                }
                .padding(20)
            }
            .navigationTitle("ARK Studio")
            .navigationBarTitleDisplayMode(.inline)
        }
    }
}
