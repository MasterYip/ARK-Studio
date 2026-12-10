// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI

/// App Store & China MIIT compliance screen ("About & Legal"):
/// - Displays app version, App Store distribution channel, and MIIT ICP filing number.
/// - Links to Privacy Policy and Terms of Service.
/// - Summarizes personal data, on-demand permissions, and zero third-party SDK usage.
/// - Offers one-tap local data clearing & privacy consent withdrawal.
public struct AboutComplianceView: View {
    @ObservedObject var coordinator: AppCoordinator
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @State private var showClearConfirmation = false

    public init(coordinator: AppCoordinator) {
        self.coordinator = coordinator
    }

    public var body: some View {
        NavigationStack {
            List {
                Section {
                    LabeledContent(
                        NSLocalizedString("about_version_label", comment: ""),
                        value: "\(coordinator.config.marketingVersion) (\(coordinator.config.buildNumber))"
                    )
                    LabeledContent(
                        NSLocalizedString("about_channel_label", comment: ""),
                        value: NSLocalizedString("about_channel_store", comment: "")
                    )
                    LabeledContent(
                        NSLocalizedString("about_icp_filing", comment: ""),
                        value: coordinator.config.icpFilingNumber.isEmpty
                            ? NSLocalizedString("about_icp_pending", comment: "")
                            : coordinator.config.icpFilingNumber
                    )
                } footer: {
                    Text(NSLocalizedString("about_store_updates_hint", comment: ""))
                }

                Section(header: Text(NSLocalizedString("about_legal_section", comment: ""))) {
                    Button {
                        openURL(coordinator.config.privacyPolicyUrl)
                    } label: {
                        HStack {
                            Text(NSLocalizedString("about_privacy_policy", comment: ""))
                            Spacer()
                            Image(systemName: "arrow.up.right.square")
                                .foregroundStyle(.secondary)
                        }
                    }

                    Button {
                        openURL(coordinator.config.termsOfServiceUrl)
                    } label: {
                        HStack {
                            Text(NSLocalizedString("about_terms_of_service", comment: ""))
                            Spacer()
                            Image(systemName: "arrow.up.right.square")
                                .foregroundStyle(.secondary)
                        }
                    }
                }

                Section(header: Text(NSLocalizedString("about_data_summary_title", comment: ""))) {
                    Text(NSLocalizedString("about_data_summary_body", comment: ""))
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        .padding(.vertical, 4)
                }

                Section(
                    header: Text(NSLocalizedString("about_data_deletion_title", comment: "")),
                    footer: Text(NSLocalizedString("about_data_deletion_body", comment: ""))
                ) {
                    Button(role: .destructive) {
                        showClearConfirmation = true
                    } label: {
                        Text(NSLocalizedString("about_clear_local_data", comment: ""))
                    }
                }
            }
            .navigationTitle(NSLocalizedString("about_title", comment: ""))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(NSLocalizedString("action_done", comment: "")) { dismiss() }
                }
            }
            .alert(
                NSLocalizedString("about_clear_confirm_title", comment: ""),
                isPresented: $showClearConfirmation
            ) {
                Button(NSLocalizedString("about_clear_confirm_action", comment: ""), role: .destructive) {
                    Task {
                        await coordinator.clearAllLocalDataAndWithdrawConsent()
                        dismiss()
                    }
                }
                Button(NSLocalizedString("action_cancel", comment: ""), role: .cancel) {}
            } message: {
                Text(NSLocalizedString("about_clear_confirm_body", comment: ""))
            }
        }
    }
}
