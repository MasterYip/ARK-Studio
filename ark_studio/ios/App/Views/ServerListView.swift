// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
import ArkCore

/// Primary Phase-1 home screen: lists saved self-hosted ARK servers, launches
/// QR pairing / manual login / Quick Tunnel re-link, and opens the WebWorkspace.
public struct ServerListView: View {
    @ObservedObject var coordinator: AppCoordinator
    @State private var showQrScanner = false
    @State private var showManualLogin = false
    @State private var showAbout = false
    @State private var relinkTarget: SavedServer?
    @State private var pendingTunnelState: PendingTunnelPair?
    @State private var insecureHttpPrompt: InsecureHttpContext?
    @State private var isBusy = false
    @State private var localError: String?

    public init(coordinator: AppCoordinator) {
        self.coordinator = coordinator
    }

    public var body: some View {
        NavigationStack {
            List {
                if coordinator.servers.isEmpty {
                    Section {
                        VStack(alignment: .leading, spacing: 12) {
                            Text(NSLocalizedString("servers_empty_title", comment: ""))
                                .font(.headline)
                            Text(NSLocalizedString("servers_empty_body", comment: ""))
                                .font(.subheadline)
                                .foregroundStyle(.secondary)
                            HStack(spacing: 12) {
                                Button {
                                    showQrScanner = true
                                } label: {
                                    Label(NSLocalizedString("action_scan_qr", comment: ""), systemImage: "qrcode.viewfinder")
                                }
                                .buttonStyle(.borderedProminent)

                                Button {
                                    showManualLogin = true
                                } label: {
                                    Label(NSLocalizedString("action_manual_login", comment: ""), systemImage: "server.rack")
                                }
                                .buttonStyle(.bordered)
                            }
                            .padding(.top, 4)
                        }
                        .padding(.vertical, 8)
                    }
                } else {
                    Section(header: Text(NSLocalizedString("servers_section_title", comment: ""))) {
                        ForEach(coordinator.servers) { server in
                            ServerRowView(server: server) {
                                coordinator.openWorkspace(server)
                            } onRelink: {
                                relinkTarget = server
                            } onSignOut: {
                                Task { await coordinator.signOutAndRemove(server) }
                            }
                        }
                    }
                }
            }
            .navigationTitle("ARK Studio")
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button {
                        showAbout = true
                    } label: {
                        Image(systemName: "info.circle")
                    }
                    .accessibilityLabel(NSLocalizedString("about_title", comment: ""))
                }
                ToolbarItemGroup(placement: .topBarTrailing) {
                    Button {
                        showQrScanner = true
                    } label: {
                        Image(systemName: "qrcode.viewfinder")
                    }
                    .accessibilityLabel(NSLocalizedString("action_scan_qr", comment: ""))

                    Button {
                        showManualLogin = true
                    } label: {
                        Image(systemName: "plus")
                    }
                    .accessibilityLabel(NSLocalizedString("action_manual_login", comment: ""))
                }
            }
            .overlay {
                if isBusy {
                    ProgressView()
                        .padding(20)
                        .background(.ultraThinMaterial)
                        .clipShape(RoundedRectangle(cornerRadius: 12))
                }
            }
            .sheet(isPresented: $showQrScanner) {
                QrScannerView { scannedText in
                    showQrScanner = false
                    Task { await handleScannedQr(scannedText) }
                }
            }
            .sheet(isPresented: $showManualLogin) {
                ManualLoginSheet(coordinator: coordinator)
            }
            .sheet(isPresented: $showAbout) {
                AboutComplianceView(coordinator: coordinator)
            }
            .sheet(item: $relinkTarget) { server in
                RelinkServerSheet(coordinator: coordinator, server: server)
            }
            .sheet(item: $pendingTunnelState) { pending in
                TunnelConfirmSheet(
                    pending: pending,
                    coordinator: coordinator,
                    onFinished: { pendingTunnelState = nil }
                )
            }
            .alert(
                NSLocalizedString("insecure_http_title", comment: ""),
                isPresented: Binding(
                    get: { insecureHttpPrompt != nil },
                    set: { if !$0 { insecureHttpPrompt = nil } }
                ),
                presenting: insecureHttpPrompt
            ) { ctx in
                Button(NSLocalizedString("action_continue_anyway", comment: ""), role: .destructive) {
                    Task { await proceedClaim(link: ctx.link) }
                }
                Button(NSLocalizedString("action_cancel", comment: ""), role: .cancel) {}
            } message: { ctx in
                Text(String(format: NSLocalizedString("insecure_http_body", comment: ""), ctx.link.baseUrl))
            }
            .alert(
                NSLocalizedString("error_title", comment: ""),
                isPresented: Binding(
                    get: { (localError ?? coordinator.errorMessage) != nil },
                    set: {
                        if !$0 {
                            localError = nil
                            coordinator.errorMessage = nil
                        }
                    }
                )
            ) {
                Button("OK", role: .cancel) {}
            } message: {
                Text(localError ?? coordinator.errorMessage ?? "")
            }
        }
    }

    private func handleScannedQr(_ payload: String) async {
        guard let link = PairingLink.parse(payload) else {
            localError = NSLocalizedString("error_invalid_qr", comment: "")
            return
        }
        if let relinkId = link.relinkId {
            guard let existing = coordinator.store.server(matchingServerId: relinkId) else {
                localError = NSLocalizedString("error_relink_server_not_found", comment: "")
                return
            }
            isBusy = true
            defer { isBusy = false }
            do {
                let updated = try await coordinator.verifyAndRelink(server: existing, rawInput: payload)
                coordinator.openWorkspace(updated)
            } catch {
                localError = error.localizedDescription
            }
            return
        }
        if link.hasCode {
            if PairingLink.isInsecurePublic(link.baseUrl) {
                insecureHttpPrompt = InsecureHttpContext(link: link)
                return
            }
            await proceedClaim(link: link)
        } else {
            showManualLogin = true
        }
    }

    private func proceedClaim(link: PairingLink) async {
        guard let code = link.code else { return }
        isBusy = true
        defer { isBusy = false }
        let client = ArkApiClient(
            baseUrl: link.baseUrl,
            deviceId: coordinator.store.getOrCreateDeviceId()
        )
        do {
            let outcome = try await client.claim(code: code, deviceName: coordinator.deviceDisplayName)
            switch outcome {
            case .completed(let session):
                await coordinator.saveSignedInServer(baseUrl: link.baseUrl, session: session)
            case .pending(let pending):
                pendingTunnelState = PendingTunnelPair(
                    baseUrl: link.baseUrl,
                    code: code,
                    pending: pending
                )
            }
        } catch {
            localError = error.localizedDescription
        }
    }
}

private struct InsecureHttpContext: Identifiable {
    let id = UUID()
    let link: PairingLink
}

private struct PendingTunnelPair: Identifiable {
    var id: String { pending.claimId }
    let baseUrl: String
    let code: String
    let pending: PendingClaim
}

private struct ServerRowView: View {
    let server: SavedServer
    let onOpen: () -> Void
    let onRelink: () -> Void
    let onSignOut: () -> Void

    var body: some View {
        Button(action: onOpen) {
            VStack(alignment: .leading, spacing: 4) {
                HStack {
                    Text(server.name)
                        .font(.headline)
                        .foregroundStyle(.primary)
                    Spacer()
                    if server.isQuickTunnel {
                        Label("Tunnel", systemImage: "cloud.fill")
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                    }
                }
                Text(server.displayHost)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                if let session = server.session {
                    HStack(spacing: 8) {
                        if !session.user.isEmpty {
                            Text(session.user)
                        }
                        if !session.projectName.isEmpty {
                            Text("· \(session.projectName)")
                        }
                        if session.isReadOnly {
                            Text("· Read-only")
                                .foregroundStyle(.orange)
                        }
                    }
                    .font(.caption)
                    .foregroundStyle(.secondary)
                }
            }
            .padding(.vertical, 4)
        }
        .swipeActions(edge: .trailing) {
            Button(role: .destructive, action: onSignOut) {
                Label(NSLocalizedString("action_sign_out", comment: ""), systemImage: "rectangle.portrait.and.arrow.right")
            }
            if server.identity != nil {
                Button(action: onRelink) {
                    Label(NSLocalizedString("action_relink", comment: ""), systemImage: "link")
                }
                .tint(.blue)
            }
        }
        .contextMenu {
            Button(action: onOpen) {
                Label(NSLocalizedString("action_open_workspace", comment: ""), systemImage: "globe")
            }
            if server.identity != nil {
                Button(action: onRelink) {
                    Label(NSLocalizedString("action_relink", comment: ""), systemImage: "link")
                }
            }
            Button(role: .destructive, action: onSignOut) {
                Label(NSLocalizedString("action_sign_out", comment: ""), systemImage: "rectangle.portrait.and.arrow.right")
            }
        }
    }
}

private struct ManualLoginSheet: View {
    @ObservedObject var coordinator: AppCoordinator
    @Environment(\.dismiss) private var dismiss

    @State private var serverInput = ""
    @State private var username = ""
    @State private var password = ""
    @State private var readOnly = false
    @State private var isSubmitting = false
    @State private var errorText: String?
    @State private var confirmInsecureHttp = false

    var body: some View {
        NavigationStack {
            Form {
                Section(header: Text(NSLocalizedString("login_server_section", comment: ""))) {
                    TextField("https://ark.example.com or 192.168.1.20:8890", text: $serverInput)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }
                Section(header: Text(NSLocalizedString("login_account_section", comment: ""))) {
                    TextField(NSLocalizedString("login_username", comment: ""), text: $username)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    SecureField(NSLocalizedString("login_password", comment: ""), text: $password)
                    Toggle(NSLocalizedString("login_read_only", comment: ""), isOn: $readOnly)
                }
                if let errorText {
                    Section {
                        Text(errorText)
                            .foregroundStyle(.red)
                            .font(.footnote)
                    }
                }
            }
            .navigationTitle(NSLocalizedString("action_manual_login", comment: ""))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(NSLocalizedString("action_cancel", comment: "")) { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(NSLocalizedString("action_sign_in", comment: "")) {
                        attemptSubmit(allowInsecure: false)
                    }
                    .disabled(isSubmitting || serverInput.trimmingCharacters(in: .whitespaces).isEmpty)
                }
            }
            .alert(NSLocalizedString("insecure_http_title", comment: ""), isPresented: $confirmInsecureHttp) {
                Button(NSLocalizedString("action_continue_anyway", comment: ""), role: .destructive) {
                    attemptSubmit(allowInsecure: true)
                }
                Button(NSLocalizedString("action_cancel", comment: ""), role: .cancel) {}
            } message: {
                Text(String(format: NSLocalizedString("insecure_http_body", comment: ""), serverInput))
            }
        }
    }

    private func attemptSubmit(allowInsecure: Bool) {
        let halfWidth = PairingLink.halfWidth(serverInput)
        guard let normalized = ServerUrl.withoutFragment(halfWidth) else {
            errorText = NSLocalizedString("error_invalid_server_url", comment: "")
            return
        }
        if !allowInsecure && PairingLink.isInsecurePublic(normalized) {
            confirmInsecureHttp = true
            return
        }
        isSubmitting = true
        errorText = nil
        Task {
            defer { isSubmitting = false }
            let client = ArkApiClient(
                baseUrl: normalized,
                deviceId: coordinator.store.getOrCreateDeviceId()
            )
            do {
                let session = try await client.login(
                    username: username,
                    password: password,
                    readOnly: readOnly,
                    deviceName: coordinator.deviceDisplayName
                )
                await coordinator.saveSignedInServer(baseUrl: normalized, session: session)
                dismiss()
            } catch {
                errorText = error.localizedDescription
            }
        }
    }
}

private struct RelinkServerSheet: View {
    @ObservedObject var coordinator: AppCoordinator
    let server: SavedServer
    @Environment(\.dismiss) private var dismiss

    @State private var input = ""
    @State private var isVerifying = false
    @State private var errorText: String?

    var body: some View {
        NavigationStack {
            Form {
                Section(
                    header: Text(NSLocalizedString("relink_section_title", comment: "")),
                    footer: Text(NSLocalizedString("relink_section_footer", comment: ""))
                ) {
                    TextField("able-baker-charlie-delta", text: $input)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }
                if let errorText {
                    Section {
                        Text(errorText)
                            .foregroundStyle(.red)
                            .font(.footnote)
                    }
                }
            }
            .navigationTitle(NSLocalizedString("action_relink", comment: ""))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(NSLocalizedString("action_cancel", comment: "")) { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(NSLocalizedString("action_verify_relink", comment: "")) {
                        verify()
                    }
                    .disabled(isVerifying || input.trimmingCharacters(in: .whitespaces).isEmpty)
                }
            }
        }
    }

    private func verify() {
        isVerifying = true
        errorText = nil
        Task {
            defer { isVerifying = false }
            do {
                let updated = try await coordinator.verifyAndRelink(server: server, rawInput: input)
                dismiss()
                coordinator.openWorkspace(updated)
            } catch {
                errorText = error.localizedDescription
            }
        }
    }
}

private struct TunnelConfirmSheet: View {
    let pending: PendingTunnelPair
    @ObservedObject var coordinator: AppCoordinator
    let onFinished: () -> Void

    @State private var errorText: String?
    @State private var cancelled = false

    var body: some View {
        NavigationStack {
            VStack(spacing: 20) {
                Image(systemName: "checkmark.shield")
                    .font(.system(size: 44))
                    .foregroundStyle(Color.accentColor)
                Text(NSLocalizedString("tunnel_confirm_title", comment: ""))
                    .font(.title3.bold())
                Text(NSLocalizedString("tunnel_confirm_body", comment: ""))
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                Text(pending.pending.confirmCode)
                    .font(.system(size: 36, weight: .bold, design: .monospaced))
                    .tracking(4)
                    .padding(.vertical, 12)
                    .padding(.horizontal, 24)
                    .background(Color(.secondarySystemBackground))
                    .clipShape(RoundedRectangle(cornerRadius: 12))

                if let errorText {
                    Text(errorText)
                        .foregroundStyle(.red)
                        .font(.footnote)
                } else {
                    ProgressView(NSLocalizedString("tunnel_confirm_waiting", comment: ""))
                }
                Spacer()
            }
            .padding(24)
            .navigationTitle(NSLocalizedString("tunnel_confirm_nav_title", comment: ""))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(NSLocalizedString("action_cancel", comment: "")) {
                        cancelled = true
                        Task {
                            let client = ArkApiClient(baseUrl: pending.baseUrl)
                            try? await client.cancelClaim(
                                claimId: pending.pending.claimId,
                                claimSecret: pending.pending.claimSecret
                            )
                            onFinished()
                        }
                    }
                }
            }
            .task {
                await pollLoop()
            }
        }
    }

    private func pollLoop() async {
        let client = ArkApiClient(
            baseUrl: pending.baseUrl,
            deviceId: coordinator.store.getOrCreateDeviceId()
        )
        while !cancelled && !Task.isCancelled {
            try? await Task.sleep(nanoseconds: 1_500_000_000)
            if cancelled { return }
            do {
                let outcome = try await client.claimStatus(
                    code: pending.code,
                    claimId: pending.pending.claimId,
                    claimSecret: pending.pending.claimSecret
                )
                switch outcome {
                case .completed(let session):
                    await coordinator.saveSignedInServer(baseUrl: pending.baseUrl, session: session)
                    onFinished()
                    return
                case .pending:
                    continue
                }
            } catch {
                errorText = error.localizedDescription
                return
            }
        }
    }
}
