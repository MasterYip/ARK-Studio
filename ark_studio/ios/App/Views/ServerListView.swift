// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
#if canImport(UIKit)
import UIKit
#endif
import ArkCore

/// 1:1 SwiftUI alignment with Android `MainActivity.java`:
/// 1. Fixed white top header bar (ARK Prism logo + title/subtitle + circular gray Settings gear).
/// 2. Flexible gray canvas with "Servers" + count pill, empty-state card with Offline Demo CTA,
///    or Android-aligned Server Cards (status dot, name, `...` menu, URL, chips, account, Open + Refresh).
/// 3. Fixed bottom action dock (full-width primary Scan QR pill, soft-blue Account Sign-in pill,
///    conditional Re-link pill, centered pairing tip).
public struct ServerListView: View {
    @ObservedObject var coordinator: AppCoordinator
    @ObservedObject var prefs: ArkAppPreferences
    @Environment(\.colorScheme) private var scheme

    @State private var showQrScanner = false
    @State private var manualLoginContext: ManualLoginContext?
    @State private var showAppSettings = false
    @State private var showOfflineDemo = false
    @State private var relinkTarget: SavedServer?
    @State private var menuServer: SavedServer?
    @State private var deleteTarget: SavedServer?
    @State private var pendingTunnelState: PendingTunnelPair?
    @State private var insecureHttpPrompt: InsecureHttpContext?
    @State private var isBusy = false
    @State private var localError: String?

    public init(coordinator: AppCoordinator, prefs: ArkAppPreferences) {
        self.coordinator = coordinator
        self.prefs = prefs
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        VStack(spacing: 0) {
            // 1. Fixed Top Header Bar (matches Android MainActivity: Prism + Title/Subtitle + Gear)
            HStack(spacing: 10) {
                ArkPrismLogo(size: 34)
                VStack(alignment: .leading, spacing: 2) {
                    Text("ARK Studio")
                        .font(.system(size: 19, weight: .bold))
                        .foregroundStyle(p.title)
                        .lineLimit(1)
                    Text(NSLocalizedString("servers_subtitle", comment: ""))
                        .font(.system(size: 12))
                        .foregroundStyle(p.muted)
                        .lineLimit(2)
                }
                Spacer(minLength: 6)
                Button {
                    showAppSettings = true
                } label: {
                    Image(systemName: "gearshape")
                        .font(.system(size: 18, weight: .medium))
                        .foregroundStyle(p.muted)
                        .frame(width: 38, height: 38)
                        .background(p.pillBg)
                        .clipShape(Circle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(NSLocalizedString("app_settings", comment: ""))
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
            .background(p.chrome)

            ArkHairline()

            // 2. Middle Flexible Server List Region
            VStack(spacing: 0) {
                HStack(spacing: 8) {
                    Text(NSLocalizedString("change_server", comment: ""))
                        .font(.system(size: 15, weight: .bold))
                        .foregroundStyle(p.title)
                    Spacer()
                    if !coordinator.servers.isEmpty {
                        Text("\(coordinator.servers.count)")
                            .font(.system(size: 11.5, weight: .medium))
                            .foregroundStyle(p.muted)
                            .padding(.horizontal, 9)
                            .padding(.vertical, 2.5)
                            .background(p.pillBg)
                            .clipShape(Capsule())
                    }
                }
                .padding(.horizontal, 16)
                .padding(.top, 14)
                .padding(.bottom, 8)

                ScrollView {
                    VStack(spacing: 10) {
                        if coordinator.servers.isEmpty {
                            emptyStateCard(palette: p)
                        } else {
                            ForEach(coordinator.servers) { server in
                                serverCardView(server, palette: p)
                            }
                        }
                    }
                    .padding(.horizontal, 14)
                    .padding(.top, 2)
                    .padding(.bottom, 16)
                }
                .refreshable {
                    await coordinator.refreshAllStatuses()
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(p.canvas)

            // 3. Fixed Bottom Action Dock (matches Android MainActivity bottom dock)
            ArkHairline()
            VStack(spacing: 8) {
                ArkPillButton(
                    NSLocalizedString("sign_in_scan", comment: ""),
                    foreground: .white,
                    background: p.brandBlue,
                    fontSize: 14.5,
                    bold: true,
                    height: 44
                ) {
                    showQrScanner = true
                }
                .disabled(isBusy)

                ArkPillButton(
                    NSLocalizedString("sign_in_account", comment: ""),
                    foreground: p.blue,
                    background: p.blueSoft,
                    fontSize: 14,
                    bold: false,
                    height: 42
                ) {
                    manualLoginContext = ManualLoginContext(initialServerUrl: "")
                }
                .disabled(isBusy)

                if let tunnelServer = coordinator.servers.first(where: { $0.isQuickTunnel || $0.identity != nil }) {
                    ArkPillButton(
                        NSLocalizedString("action_relink", comment: ""),
                        foreground: p.title,
                        background: p.pillBg,
                        fontSize: 13.5,
                        bold: false,
                        height: 40
                    ) {
                        relinkTarget = tunnelServer
                    }
                    .disabled(isBusy)
                }

                Text(NSLocalizedString("pairing_tip", comment: ""))
                    .font(.system(size: 11.5))
                    .foregroundStyle(p.muted)
                    .multilineTextAlignment(.center)
                    .padding(.horizontal, 4)
                    .padding(.top, 2)
            }
            .padding(.horizontal, 14)
            .padding(.top, 12)
            .padding(.bottom, 14)
            .background(p.chrome)
        }
        .background(p.chrome.ignoresSafeArea())
        .overlay {
            if isBusy {
                ProgressView()
                    .padding(20)
                    .background(.ultraThinMaterial)
                    .clipShape(RoundedRectangle(cornerRadius: 12))
            }
        }
        .fullScreenCover(isPresented: $showOfflineDemo) {
            OfflineDemoView()
        }
        .fullScreenCover(isPresented: $showAppSettings) {
            AppSettingsView(coordinator: coordinator, prefs: prefs)
        }
        .sheet(isPresented: $showQrScanner) {
            QrScannerView { scannedText in
                showQrScanner = false
                Task { await handleScannedQr(scannedText) }
            }
        }
        .sheet(item: $manualLoginContext) { ctx in
            ManualLoginSheet(coordinator: coordinator, initialServerUrl: ctx.initialServerUrl)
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
        .confirmationDialog(
            menuServer?.name ?? "",
            isPresented: Binding(
                get: { menuServer != nil },
                set: { if !$0 { menuServer = nil } }
            ),
            titleVisibility: .visible
        ) {
            if let server = menuServer {
                if server.session?.isValid == true {
                    Button(NSLocalizedString("open", comment: "")) {
                        coordinator.openWorkspace(server)
                    }
                    Button(NSLocalizedString("action_refresh", comment: "")) {
                        Task { await coordinator.refreshSessionStatus(for: server) }
                    }
                } else {
                    Button(NSLocalizedString("sign_in_account", comment: "")) {
                        manualLoginContext = ManualLoginContext(initialServerUrl: server.serverUrl)
                    }
                }
                if server.isQuickTunnel || server.identity != nil {
                    Button(NSLocalizedString("action_relink", comment: "")) {
                        relinkTarget = server
                    }
                }
                if server.session?.isValid == true {
                    Button(NSLocalizedString("action_sign_out", comment: "")) {
                        Task { await coordinator.signOutKeepingServer(server) }
                    }
                }
                Button(NSLocalizedString("action_delete_server", comment: ""), role: .destructive) {
                    deleteTarget = server
                }
                Button(NSLocalizedString("action_cancel", comment: ""), role: .cancel) {}
            }
        }
        .alert(
            NSLocalizedString("action_delete_server", comment: ""),
            isPresented: Binding(
                get: { deleteTarget != nil },
                set: { if !$0 { deleteTarget = nil } }
            ),
            presenting: deleteTarget
        ) { server in
            Button(NSLocalizedString("action_delete_server", comment: ""), role: .destructive) {
                Task { await coordinator.signOutAndRemove(server) }
            }
            Button(NSLocalizedString("action_cancel", comment: ""), role: .cancel) {}
        } message: { server in
            Text(server.serverUrl)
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
            Button(NSLocalizedString("action_ok", comment: ""), role: .cancel) {}
        } message: {
            Text(localError ?? coordinator.errorMessage ?? "")
        }
        .alert(
            NSLocalizedString("notice_title", comment: ""),
            isPresented: Binding(
                get: { coordinator.statusMessage != nil },
                set: { if !$0 { coordinator.statusMessage = nil } }
            )
        ) {
            Button(NSLocalizedString("action_ok", comment: ""), role: .cancel) {}
        } message: {
            Text(coordinator.statusMessage ?? "")
        }
    }

    // MARK: - Empty State Card (matches Android MainActivity.render empty card)

    private func emptyStateCard(palette p: ArkPalette) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(NSLocalizedString("no_servers_title", comment: ""))
                .font(.system(size: 16, weight: .bold))
                .foregroundStyle(p.title)
            Text(NSLocalizedString("no_servers_body", comment: ""))
                .font(.system(size: 13.5))
                .foregroundStyle(p.muted)
                .lineSpacing(3)
                .fixedSize(horizontal: false, vertical: true)
            ArkPillButton(
                NSLocalizedString("offline_demo_entry", comment: ""),
                foreground: p.blue,
                background: p.blueSoft,
                fontSize: 13.5,
                bold: false,
                height: 40
            ) {
                showOfflineDemo = true
            }
            .padding(.top, 6)
        }
        .padding(18)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(p.surface)
        .clipShape(RoundedRectangle(cornerRadius: 14))
        .overlay(RoundedRectangle(cornerRadius: 14).stroke(p.border, lineWidth: 0.8))
    }

    // MARK: - Server Card (matches Android MainActivity.card)

    private func serverCardView(_ server: SavedServer, palette p: ArkPalette) -> some View {
        let state = coordinator.serverStates[server.id]
        let hasSession = server.session?.isValid == true
        let isUnreachable: Bool = {
            if case .unreachable = state { return true }
            return false
        }()
        let isRefreshing: Bool = (state == .checking)
        let dotColor: Color = isUnreachable ? p.roleBase(.error) : (hasSession ? p.roleBase(.ok) : p.muted.opacity(0.5))
        let isPrimary = coordinator.servers.first?.id == server.id && hasSession

        return VStack(alignment: .leading, spacing: 7) {
            // Top row: status dot + server name + `...` button
            HStack(spacing: 8) {
                Circle()
                    .fill(dotColor)
                    .frame(width: 8, height: 8)
                Text(server.name)
                    .font(.system(size: 16, weight: .bold))
                    .foregroundStyle(p.title)
                    .lineLimit(1)
                Spacer()
                Button {
                    menuServer = server
                } label: {
                    Image(systemName: "ellipsis")
                        .font(.system(size: 15, weight: .semibold))
                        .foregroundStyle(p.muted)
                        .frame(width: 32, height: 32)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }

            // URL row
            Text(server.serverUrl)
                .font(.system(size: 12.5))
                .foregroundStyle(p.muted)
                .lineLimit(1)

            // Status chips row (horizontal scroll, no clipping)
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    if isPrimary {
                        ArkStatusChip(NSLocalizedString("server_active", comment: ""), foreground: p.blue, background: p.blueSoft)
                    }
                    if let session = server.session, session.isValid {
                        ArkStatusChip(
                            NSLocalizedString(session.isReadOnly ? "perm_read_only" : "perm_full", comment: ""),
                            foreground: session.isReadOnly ? p.roleBase(.warn) : p.roleBase(.ok),
                            background: session.isReadOnly ? p.roleBg(.warn) : p.roleBg(.ok)
                        )
                    }
                    if PairingLink.isInsecurePublic(server.serverUrl) {
                        ArkStatusChip(
                            NSLocalizedString("chip_unencrypted", comment: ""),
                            foreground: p.roleBase(.error),
                            background: p.roleBg(.error)
                        )
                    }
                    if server.isQuickTunnel {
                        ArkStatusChip(
                            NSLocalizedString("chip_tunnel", comment: ""),
                            foreground: p.blue,
                            background: p.blueSoft
                        )
                    }
                    if isUnreachable {
                        ArkStatusChip(
                            NSLocalizedString("server_unreachable", comment: ""),
                            foreground: p.roleBase(.error),
                            background: p.roleBg(.error)
                        )
                    }
                }
            }

            // Account line
            Text(accountSummary(for: server))
                .font(.system(size: 12.5))
                .foregroundStyle(p.body)
                .lineLimit(1)

            if case .unreachable(let errMsg) = state {
                Text(errMsg)
                    .font(.system(size: 12))
                    .foregroundStyle(p.roleBase(.error))
                    .lineLimit(1)
                if server.isQuickTunnel {
                    Button {
                        relinkTarget = server
                    } label: {
                        Text(NSLocalizedString("relink_prompt", comment: "") + "  ›")
                            .font(.system(size: 13.5, weight: .semibold))
                            .foregroundStyle(p.blue)
                    }
                    .buttonStyle(.plain)
                }
            }

            // Action row: Primary Zhihu Blue "Open"/"Sign in" + Secondary "Refresh"
            HStack(spacing: 8) {
                ArkPillButton(
                    NSLocalizedString(hasSession ? "open" : "action_sign_in", comment: ""),
                    foreground: .white,
                    background: p.brandBlue,
                    fontSize: 13.5,
                    bold: true,
                    height: 38
                ) {
                    if hasSession {
                        coordinator.openWorkspace(server)
                    } else {
                        manualLoginContext = ManualLoginContext(initialServerUrl: server.serverUrl)
                    }
                }

                if hasSession {
                    ArkPillButton(
                        NSLocalizedString(isRefreshing ? "refreshing" : "action_refresh", comment: ""),
                        foreground: isRefreshing ? p.muted : p.title,
                        background: p.pillBg,
                        fontSize: 13.5,
                        bold: false,
                        height: 38
                    ) {
                        Task { await coordinator.refreshSessionStatus(for: server) }
                    }
                    .disabled(isRefreshing)
                }
            }
            .padding(.top, 4)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 13)
        .background(p.surface)
        .clipShape(RoundedRectangle(cornerRadius: 14))
        .overlay(RoundedRectangle(cornerRadius: 14).stroke(p.border, lineWidth: 0.8))
        .contentShape(Rectangle())
        .onTapGesture {
            if hasSession {
                coordinator.openWorkspace(server)
            } else {
                manualLoginContext = ManualLoginContext(initialServerUrl: server.serverUrl)
            }
        }
    }

    private func accountSummary(for server: SavedServer) -> String {
        guard let session = server.session, session.isValid else {
            return NSLocalizedString("not_signed_in", comment: "")
        }
        let user = session.user.isEmpty ? "—" : session.user
        let via = NSLocalizedString(session.source == AccountSession.sourcePassword ? "via_password" : "via_qr", comment: "")
        if session.projectName.isEmpty {
            return "\(user) · \(via)"
        }
        return "\(user) · \(session.projectName) · \(via)"
    }

    private func handleScannedQr(_ payload: String) async {
        guard !isBusy else { return }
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
                if updated.session?.isValid == true {
                    coordinator.openWorkspace(updated)
                }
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
            manualLoginContext = ManualLoginContext(initialServerUrl: link.baseUrl)
        }
    }

    private func proceedClaim(link: PairingLink) async {
        guard !isBusy, let code = link.code else { return }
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
            localError = mapAuthError(error)
        }
    }
}

private struct ManualLoginContext: Identifiable {
    let id = UUID()
    let initialServerUrl: String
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

private func mapAuthError(_ error: Error) -> String {
    guard let apiError = error as? ApiError else {
        return error.localizedDescription
    }
    if apiError.code == ApiError.tunnelDownCode {
        return NSLocalizedString("error_tunnel_down", comment: "")
    }
    if apiError.isUnreachable {
        return NSLocalizedString("error_server_unreachable", comment: "")
    }
    switch apiError.code {
    case "AUTH_INVALID":
        return NSLocalizedString("error_auth_invalid", comment: "")
    case "AUTH_RATE_LIMITED":
        return String(
            format: NSLocalizedString("error_auth_rate_limited", comment: ""),
            max(1, apiError.retryAfter)
        )
    case "AUTH_NOT_CONFIGURED":
        return NSLocalizedString("error_auth_not_configured", comment: "")
    case "HTTP_404":
        return NSLocalizedString("error_http_404_old_server", comment: "")
    case "PAIRING_REJECTED":
        return NSLocalizedString("error_pairing_rejected", comment: "")
    case "PAIRING_CONFIRM_EXPIRED":
        return NSLocalizedString("error_pairing_confirm_expired", comment: "")
    default:
        return apiError.message
    }
}

private struct ManualLoginSheet: View {
    @ObservedObject var coordinator: AppCoordinator
    @Environment(\.dismiss) private var dismiss

    @State private var serverInput: String
    @State private var username = ""
    @State private var password = ""
    @State private var readOnly = false
    @State private var isSubmitting = false
    @State private var errorText: String?
    @State private var confirmInsecureHttp = false

    init(coordinator: AppCoordinator, initialServerUrl: String = "") {
        self.coordinator = coordinator
        self._serverInput = State(initialValue: initialServerUrl)
    }

    var body: some View {
        NavigationStack {
            Form {
                Section(
                    header: Text(NSLocalizedString("login_server_section", comment: "")),
                    footer: Text(NSLocalizedString("login_https_guidance", comment: ""))
                ) {
                    TextField(NSLocalizedString("login_server_placeholder", comment: ""), text: $serverInput)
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
            .navigationTitle(NSLocalizedString("sign_in_account", comment: ""))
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
                guard session.isValid else {
                    errorText = NSLocalizedString("error_invalid_session", comment: "")
                    return
                }
                await coordinator.saveSignedInServer(baseUrl: normalized, session: session)
                dismiss()
            } catch {
                errorText = mapAuthError(error)
            }
        }
    }
}

struct RelinkServerSheet: View {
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
                if updated.session?.isValid == true {
                    coordinator.openWorkspace(updated)
                }
            } catch {
                errorText = mapAuthError(error)
            }
        }
    }
}

private struct TunnelConfirmSheet: View {
    let pending: PendingTunnelPair
    @ObservedObject var coordinator: AppCoordinator
    let onFinished: () -> Void

    @State private var errorText: String?
    @State private var retrying = false
    @State private var cancelled = false
    @State private var completed = false
    @State private var deadline: Date

    init(
        pending: PendingTunnelPair,
        coordinator: AppCoordinator,
        onFinished: @escaping () -> Void
    ) {
        self.pending = pending
        self.coordinator = coordinator
        self.onFinished = onFinished
        let ttl = pending.pending.expiresIn > 0 ? max(10, pending.pending.expiresIn) : 180
        self._deadline = State(initialValue: Date().addingTimeInterval(TimeInterval(ttl)))
    }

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
                Text(Self.formatConfirmCode(pending.pending.confirmCode))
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
                        .multilineTextAlignment(.center)
                } else {
                    TimelineView(.periodic(from: .now, by: 1)) { context in
                        let countdown = Self.formatCountdown(until: deadline, now: context.date)
                        let key = retrying ? "tunnel_confirm_retrying_countdown" : "tunnel_confirm_waiting_countdown"
                        ProgressView(String(format: NSLocalizedString(key, comment: ""), countdown))
                    }
                }
                Spacer()
            }
            .padding(24)
            .navigationTitle(NSLocalizedString("tunnel_confirm_nav_title", comment: ""))
            .navigationBarTitleDisplayMode(.inline)
            .interactiveDismissDisabled(true)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(NSLocalizedString(errorText == nil ? "action_cancel" : "action_done", comment: "")) {
                        cancelAndClose()
                    }
                }
            }
            .task {
                await pollLoop()
            }
        }
    }

    private func cancelAndClose() {
        guard !cancelled && !completed else {
            onFinished()
            return
        }
        cancelled = true
        if errorText != nil {
            onFinished()
            return
        }
        Task {
            let client = ArkApiClient(baseUrl: pending.baseUrl)
            try? await client.cancelClaim(
                claimId: pending.pending.claimId,
                claimSecret: pending.pending.claimSecret
            )
            onFinished()
        }
    }

    private func pollLoop() async {
        let client = ArkApiClient(
            baseUrl: pending.baseUrl,
            deviceId: coordinator.store.getOrCreateDeviceId()
        )
        var intervalSeconds = min(10, max(1, pending.pending.pollAfter > 0 ? pending.pending.pollAfter : 2))

        while !cancelled && !Task.isCancelled {
            if Date() >= deadline {
                errorText = NSLocalizedString("error_pairing_confirm_expired", comment: "")
                return
            }
            try? await Task.sleep(nanoseconds: UInt64(intervalSeconds) * 1_000_000_000)
            if cancelled || Task.isCancelled { return }
            if Date() >= deadline {
                errorText = NSLocalizedString("error_pairing_confirm_expired", comment: "")
                return
            }
            do {
                let outcome = try await client.claimStatus(
                    code: pending.code,
                    claimId: pending.pending.claimId,
                    claimSecret: pending.pending.claimSecret
                )
                retrying = false
                switch outcome {
                case .completed(let session):
                    completed = true
                    await coordinator.saveSignedInServer(baseUrl: pending.baseUrl, session: session)
                    onFinished()
                    return
                case .pending(let updated):
                    if updated.pollAfter > 0 {
                        intervalSeconds = min(10, max(1, updated.pollAfter))
                    }
                    if updated.expiresIn > 0 {
                        deadline = Date().addingTimeInterval(TimeInterval(updated.expiresIn))
                    }
                    continue
                }
            } catch let apiError as ApiError {
                if apiError.isNetwork || apiError.status >= 500 {
                    retrying = true
                    continue
                }
                errorText = mapAuthError(apiError)
                return
            } catch {
                retrying = true
                continue
            }
        }
    }

    private static func formatConfirmCode(_ code: String) -> String {
        let clean = code.trimmingCharacters(in: .whitespacesAndNewlines)
        guard clean.count == 6 else { return clean }
        let mid = clean.index(clean.startIndex, offsetBy: 3)
        return "\(clean[..<mid]) \(clean[mid...])"
    }

    private static func formatCountdown(until deadline: Date, now: Date) -> String {
        let seconds = max(0, Int(deadline.timeIntervalSince(now)))
        return String(format: "%d:%02d", seconds / 60, seconds % 60)
    }
}
