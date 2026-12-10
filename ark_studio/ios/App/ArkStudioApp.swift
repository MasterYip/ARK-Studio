// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
import WebKit
import ArkCore

/// App-level build configuration read from Info.plist (configurable per release target).
public struct AppConfiguration: Sendable {
    public let privacyPolicyUrl: URL
    public let termsOfServiceUrl: URL
    public let icpFilingNumber: String
    public let marketingVersion: String
    public let buildNumber: String

    public static var current: AppConfiguration {
        let info = Bundle.main.infoDictionary ?? [:]
        let privacyRaw = (info["ARKPrivacyPolicyURL"] as? String)?
            .trimmingCharacters(in: .whitespacesAndNewlines)
            ?? "https://masteryip.github.io/ark-studio-site/privacy/"
        let termsRaw = (info["ARKTermsOfServiceURL"] as? String)?
            .trimmingCharacters(in: .whitespacesAndNewlines)
            ?? "https://masteryip.github.io/ark-studio-site/terms/"
        let icp = (info["ARKIcpFilingNumber"] as? String)?
            .trimmingCharacters(in: .whitespacesAndNewlines)
            ?? ""
        let version = (info["CFBundleShortVersionString"] as? String) ?? "2.3.7"
        let build = (info["CFBundleVersion"] as? String) ?? "80"

        return AppConfiguration(
            privacyPolicyUrl: URL(string: privacyRaw)
                ?? URL(string: "https://masteryip.github.io/ark-studio-site/privacy/")!,
            termsOfServiceUrl: URL(string: termsRaw)
                ?? URL(string: "https://masteryip.github.io/ark-studio-site/terms/")!,
            icpFilingNumber: icp,
            marketingVersion: version,
            buildNumber: build
        )
    }
}

/// Coordinates privacy consent, Keychain server storage, pairing/relink flows,
/// and active WebView workspace selection.
///
/// Compliance invariant: zero network calls and zero device ID creation occur
/// while `needsPrivacyConsent` is `true`.
@MainActor
public final class AppCoordinator: ObservableObject {
    @Published public var needsPrivacyConsent: Bool
    @Published public var servers: [SavedServer] = []
    @Published public var activeServer: SavedServer?
    @Published public var statusMessage: String?
    @Published public var errorMessage: String?

    public let config: AppConfiguration
    public let store: KeychainStore
    public let consent: PrivacyConsentState

    public init(
        config: AppConfiguration = .current,
        store: KeychainStore = KeychainStore(),
        consent: PrivacyConsentState = PrivacyConsentState()
    ) {
        self.config = config
        self.store = store
        self.consent = consent
        self.needsPrivacyConsent = consent.isPending
        if !consent.isPending {
            self.servers = store.listServers()
        }
    }

    public var deviceDisplayName: String {
        #if os(iOS)
        return UIDevice.current.name
        #else
        return "iOS Device"
        #endif
    }

    public func acceptPrivacyConsent() {
        consent.accept()
        needsPrivacyConsent = false
        servers = store.listServers()
    }

    public func reloadServers() {
        guard !needsPrivacyConsent else { return }
        servers = store.listServers()
    }

    public func openWorkspace(_ server: SavedServer) {
        var updated = server
        updated.lastOpenedAt = Date().timeIntervalSince1970
        try? store.upsert(updated)
        reloadServers()
        activeServer = updated
    }

    public func closeWorkspace() {
        activeServer = nil
        reloadServers()
    }

    /// Saves a freshly signed-in server after optionally fetching and pinning its P-256 identity.
    public func saveSignedInServer(
        baseUrl: String,
        name: String? = nil,
        session: AccountSession
    ) async {
        guard !needsPrivacyConsent else { return }
        let normalized = ServerUrl.withoutFragment(baseUrl) ?? baseUrl
        var pinnedIdentity = store.server(matchingUrl: normalized)?.identity

        if pinnedIdentity == nil {
            let nonce = ServerIdentity.newNonce()
            let client = ArkApiClient(baseUrl: normalized)
            if let answer = try? await client.identity(nonce: nonce) {
                let check = ServerIdentity.check(baseUrl: normalized, nonce: nonce, answer: answer)
                if check.ok {
                    pinnedIdentity = check.identity
                }
            }
        }

        let server = SavedServer(
            serverUrl: normalized,
            name: name ?? store.server(matchingUrl: normalized)?.name,
            identity: pinnedIdentity,
            session: session,
            lastOpenedAt: Date().timeIntervalSince1970
        )
        do {
            try store.upsert(server)
            reloadServers()
            activeServer = server
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    /// Verifies a restarted Cloudflare Quick Tunnel URL against a server's pinned P-256 key
    /// before migrating the stored session token.
    public func verifyAndRelink(server: SavedServer, rawInput: String) async throws -> SavedServer {
        guard let link = PairingLink.parseRelinkInput(rawInput) else {
            throw ApiError(status: 0, code: "INVALID_URL", message: NSLocalizedString("error_invalid_server_url", comment: ""))
        }
        guard let storedIdentity = server.identity else {
            throw ApiError(status: 0, code: "NO_PINNED_IDENTITY", message: NSLocalizedString("error_no_pinned_identity", comment: ""))
        }
        if let relinkId = link.relinkId, relinkId != storedIdentity.serverId {
            throw ApiError(status: 0, code: "WRONG_SERVER", message: NSLocalizedString("error_relink_wrong_server", comment: ""))
        }
        let nonce = ServerIdentity.newNonce()
        let client = ArkApiClient(baseUrl: link.baseUrl)
        let answer = try await client.identity(nonce: nonce)
        let check = ServerIdentity.check(
            baseUrl: link.baseUrl,
            nonce: nonce,
            answer: answer,
            storedId: storedIdentity.serverId,
            storedKey: storedIdentity.publicKey
        )
        guard check.ok, let verified = check.identity else {
            throw ApiError(
                status: 0,
                code: check.problem.rawValue.uppercased(),
                message: String(format: NSLocalizedString("error_identity_check_failed", comment: ""), check.problem.rawValue)
            )
        }
        guard let updated = try store.relink(
            serverId: storedIdentity.serverId,
            newBaseUrl: link.baseUrl,
            verifiedIdentity: verified
        ) else {
            throw ApiError(status: 0, code: "NOT_FOUND", message: "Server record not found")
        }
        reloadServers()
        return updated
    }

    public func refreshSessionStatus(for server: SavedServer) async -> SessionStatusPayload? {
        guard !needsPrivacyConsent, let session = server.session, session.isValid else { return nil }
        let client = ArkApiClient(
            baseUrl: server.serverUrl,
            token: session.token,
            deviceId: store.getOrCreateDeviceId()
        )
        do {
            let status = try await client.sessionStatus()
            if status.authenticated {
                var updated = server
                updated.session = status.apply(to: session)
                try? store.upsert(updated)
                reloadServers()
            }
            return status
        } catch {
            return nil
        }
    }

    public func signOutAndRemove(_ server: SavedServer) async {
        if let session = server.session, session.isValid {
            let client = ArkApiClient(
                baseUrl: server.serverUrl,
                token: session.token,
                deviceId: store.existingDeviceId() ?? ""
            )
            try? await client.signOut()
        }
        try? store.remove(serverUrl: server.serverUrl)
        if activeServer?.id == server.id {
            activeServer = nil
        }
        reloadServers()
    }

    /// Clears all Keychain credentials, WKWebView cookies/caches, and revokes privacy consent.
    public func clearAllLocalDataAndWithdrawConsent() async {
        activeServer = nil
        servers = []
        try? store.clearAll()
        consent.revoke()

        let dataStore = WKWebsiteDataStore.default()
        let allTypes = WKWebsiteDataStore.allWebsiteDataTypes()
        await withCheckedContinuation { continuation in
            dataStore.removeData(ofTypes: allTypes, modifiedSince: .distantPast) {
                continuation.resume()
            }
        }
        needsPrivacyConsent = true
    }
}

@main
public struct ArkStudioApp: App {
    @StateObject private var coordinator = AppCoordinator()

    public init() {}

    public var body: some Scene {
        WindowGroup {
            Group {
                if coordinator.needsPrivacyConsent {
                    PrivacyConsentView(coordinator: coordinator)
                } else if let server = coordinator.activeServer, let session = server.session {
                    WebWorkspaceView(
                        server: server,
                        session: session,
                        deviceId: coordinator.store.getOrCreateDeviceId(),
                        onExitToServers: { coordinator.closeWorkspace() },
                        onSessionExpired: {
                            coordinator.closeWorkspace()
                            coordinator.errorMessage = NSLocalizedString("error_session_expired", comment: "")
                        }
                    )
                } else {
                    ServerListView(coordinator: coordinator)
                }
            }
        }
    }
}
