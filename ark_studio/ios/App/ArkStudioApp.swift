// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
import WebKit
#if canImport(UIKit)
import UIKit
#endif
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
        let version = (info["CFBundleShortVersionString"] as? String) ?? "2.5.3"
        let build = (info["CFBundleVersion"] as? String) ?? "165"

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

/// Last known reachability/session status displayed on server list rows.
public enum ServerReachabilityState: Equatable, Sendable {
    case checking
    case online
    case signedOut
    case unreachable(String)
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
    @Published public var relinkPromptServer: SavedServer?
    @Published public var serverStates: [String: ServerReachabilityState] = [:]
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
            let loaded = store.listServers()
            self.servers = loaded
            // Auto-open the most recently used server when a valid session already exists.
            if let lastActive = loaded.first(where: { $0.session?.isValid == true }) {
                self.activeServer = lastActive
            }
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
        guard server.session?.isValid == true else { return }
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
        guard session.isValid else {
            errorMessage = NSLocalizedString("error_invalid_session", comment: "")
            return
        }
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
            serverStates[server.id] = .online
            reloadServers()
            activeServer = server
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    /// Persists a verified P-256 identity discovered on first tunnel check.
    public func updatePinnedIdentity(for server: SavedServer, identity: ServerIdentity) {
        guard !needsPrivacyConsent else { return }
        var updated = server
        updated.identity = identity
        try? store.upsert(updated)
        reloadServers()
        if activeServer?.id == server.id {
            activeServer?.identity = identity
        }
    }

    /// Verifies a restarted Cloudflare Quick Tunnel URL against a server's pinned P-256 key
    /// before migrating the stored session token and removing the old tunnel cookie.
    public func verifyAndRelink(server: SavedServer, rawInput: String) async throws -> SavedServer {
        guard let link = PairingLink.parseRelinkInput(rawInput) else {
            throw ApiError(status: 0, code: "INVALID_URL", message: NSLocalizedString("error_invalid_server_url", comment: ""))
        }
        if PairingLink.isInsecurePublic(link.baseUrl) {
            throw ApiError(status: 0, code: "INSECURE_HTTP", message: NSLocalizedString("error_relink_https_only", comment: ""))
        }
        guard let storedIdentity = server.identity else {
            throw ApiError(status: 0, code: "NO_PINNED_IDENTITY", message: NSLocalizedString("error_no_pinned_identity", comment: ""))
        }
        if let relinkId = link.relinkId, relinkId != storedIdentity.serverId {
            throw ApiError(status: 0, code: "WRONG_SERVER", message: NSLocalizedString("error_relink_wrong_server", comment: ""))
        }
        if ServerUrl.sameServer(server.serverUrl, link.baseUrl) {
            statusMessage = NSLocalizedString("relink_same_server", comment: "")
            return server
        }

        let oldUrl = server.serverUrl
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
            throw ApiError(status: 0, code: "NOT_FOUND", message: NSLocalizedString("error_relink_server_not_found", comment: ""))
        }
        await Self.clearArkMobileCookie(for: oldUrl)
        serverStates.removeValue(forKey: server.id)
        serverStates[updated.id] = .online
        reloadServers()
        if activeServer?.id == server.id || activeServer?.identity?.serverId == storedIdentity.serverId {
            activeServer = updated
        }
        return updated
    }

    @discardableResult
    public func refreshSessionStatus(for server: SavedServer) async -> SessionStatusPayload? {
        guard !needsPrivacyConsent else { return nil }
        guard let session = server.session, session.isValid else {
            serverStates[server.id] = .signedOut
            return nil
        }
        serverStates[server.id] = .checking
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
                serverStates[updated.id] = .online
                reloadServers()
            } else {
                serverStates[server.id] = .signedOut
            }
            return status
        } catch let error as ApiError {
            if error.isSignedOut {
                serverStates[server.id] = .signedOut
            } else {
                serverStates[server.id] = .unreachable(error.message)
            }
            return nil
        } catch {
            serverStates[server.id] = .unreachable(error.localizedDescription)
            return nil
        }
    }

    public func refreshAllStatuses() async {
        guard !needsPrivacyConsent else { return }
        let snapshot = servers
        for server in snapshot {
            await refreshSessionStatus(for: server)
        }
    }

    /// Revokes the device session and clears the `ark_mobile` cookie while keeping the server record.
    public func signOutKeepingServer(_ server: SavedServer) async {
        if let session = server.session, session.isValid {
            let client = ArkApiClient(
                baseUrl: server.serverUrl,
                token: session.token,
                deviceId: store.existingDeviceId() ?? ""
            )
            try? await client.signOut()
        }
        await Self.clearArkMobileCookie(for: server.serverUrl)
        var updated = server
        updated.session = nil
        try? store.upsert(updated)
        serverStates[updated.id] = .signedOut
        if activeServer?.id == server.id {
            activeServer = nil
        }
        reloadServers()
    }

    /// Revokes the device session, clears the `ark_mobile` cookie, and deletes the server record.
    public func signOutAndRemove(_ server: SavedServer) async {
        if let session = server.session, session.isValid {
            let client = ArkApiClient(
                baseUrl: server.serverUrl,
                token: session.token,
                deviceId: store.existingDeviceId() ?? ""
            )
            try? await client.signOut()
        }
        await Self.clearArkMobileCookie(for: server.serverUrl)
        try? store.remove(serverUrl: server.serverUrl)
        serverStates.removeValue(forKey: server.id)
        if activeServer?.id == server.id {
            activeServer = nil
        }
        reloadServers()
    }

    /// Removes `ark_mobile` cookies belonging to `serverUrl`'s host from `WKHTTPCookieStore`.
    public static func clearArkMobileCookie(for serverUrl: String) async {
        let targetHost = ServerIdentity.hostOf(serverUrl)
        guard !targetHost.isEmpty else { return }
        let cookieStore = WKWebsiteDataStore.default().httpCookieStore
        let cookies: [HTTPCookie] = await withCheckedContinuation { continuation in
            cookieStore.getAllCookies { list in
                continuation.resume(returning: list)
            }
        }
        let matching = cookies.filter { cookie in
            guard cookie.name == "ark_mobile" else { return false }
            var domain = cookie.domain.lowercased()
            if domain.hasPrefix(".") {
                domain.removeFirst()
            }
            if domain.hasPrefix("[") && domain.hasSuffix("]") {
                domain = String(domain.dropFirst().dropLast())
            }
            return domain == targetHost
        }
        for cookie in matching {
            await withCheckedContinuation { (continuation: CheckedContinuation<Void, Never>) in
                cookieStore.delete(cookie) {
                    continuation.resume()
                }
            }
        }
    }

    /// Clears all Keychain credentials, WKWebView cookies/caches, and revokes privacy consent.
    public func clearAllLocalDataAndWithdrawConsent() async {
        activeServer = nil
        relinkPromptServer = nil
        servers = []
        serverStates = [:]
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
    @StateObject private var prefs = ArkAppPreferences()
    @State private var showSplash: Bool
    @State private var initialTab: WorkspaceShellView.Tab = .feed
    @State private var initialRoute: String?
    @State private var debugOfflineDemo = false
    @State private var debugAppSettings = false

    public init() {
        #if DEBUG
        let args = ProcessInfo.processInfo.arguments
        let skipSplash = args.contains("--ark-skip-splash")
        self._showSplash = State(initialValue: !skipSplash)
        #else
        self._showSplash = State(initialValue: true)
        #endif
    }

    public var body: some Scene {
        WindowGroup {
            ZStack {
                Group {
                    if coordinator.needsPrivacyConsent {
                        PrivacyConsentView(coordinator: coordinator)
                    } else if let server = coordinator.activeServer, let session = server.session, session.isValid {
                        WorkspaceShellView(
                            coordinator: coordinator,
                            prefs: prefs,
                            server: server,
                            session: session,
                            deviceId: coordinator.store.getOrCreateDeviceId(),
                            initialTab: initialTab,
                            initialRoute: initialRoute
                        )
                        .id("\(server.id)|\(server.serverUrl)")
                    } else {
                        ServerListView(coordinator: coordinator, prefs: prefs)
                    }
                }
                .sheet(item: $coordinator.relinkPromptServer) { server in
                    RelinkServerSheet(coordinator: coordinator, server: server)
                }
                .fullScreenCover(isPresented: $debugOfflineDemo) {
                    OfflineDemoView(onPairNow: { debugOfflineDemo = false })
                }
                .fullScreenCover(isPresented: $debugAppSettings) {
                    AppSettingsView(coordinator: coordinator, prefs: prefs)
                }

                if showSplash {
                    NodeSeaSplashView {
                        withAnimation(.easeOut(duration: 0.3)) {
                            showSplash = false
                        }
                    }
                    .transition(.opacity)
                    .zIndex(10)
                }
            }
            .preferredColorScheme(prefs.appearance.colorScheme)
            .dynamicTypeSize(prefs.fontSize.dynamicTypeSize)
            .onAppear {
                #if DEBUG
                applyDebugLaunchArgsIfPresent()
                #endif
            }
        }
    }

    #if DEBUG
    private func applyDebugLaunchArgsIfPresent() {
        let args = ProcessInfo.processInfo.arguments
        func argValue(_ flag: String) -> String? {
            guard let idx = args.firstIndex(of: flag), idx + 1 < args.count else { return nil }
            return args[idx + 1]
        }

        if let theme = argValue("--ark-appearance") {
            switch theme.lowercased() {
            case "light": prefs.appearance = .light
            case "dark": prefs.appearance = .dark
            default: prefs.appearance = .system
            }
        }

        if args.contains("--ark-accept-consent"), coordinator.needsPrivacyConsent {
            coordinator.acceptPrivacyConsent()
        }

        if let route = argValue("--ark-route") {
            switch route {
            case "offline_demo":
                debugOfflineDemo = true
                return
            case "app_settings":
                debugAppSettings = true
                return
            case "server_list":
                coordinator.closeWorkspace()
            case "server_list_empty":
                coordinator.activeServer = nil
                coordinator.servers = []
                return
            case "map_roadmap", "map_graph", "map_timeline":
                initialTab = .map
                initialRoute = route
            case "messages":
                initialTab = .messages
                initialRoute = route
            case "me", "workspace_settings", "token_curve_dialog":
                initialTab = .me
                initialRoute = route
            default:
                initialTab = .feed
                initialRoute = route
            }
        }

        if let mockUrl = argValue("--ark-mock-server"), !mockUrl.isEmpty {
            let mockToken = argValue("--ark-mock-token") ?? "arkm_rrsi_demo_token"
            let mockUser = argValue("--ark-mock-user") ?? "MasterYip"
            let mockProject = argValue("--ark-mock-project") ?? "prj_demo"
            let mockProjectName = argValue("--ark-mock-project-name") ?? "ARK_Develop"
            let session = AccountSession(
                serverUrl: mockUrl,
                token: mockToken,
                user: mockUser,
                permission: "full",
                projectId: mockProject,
                projectName: mockProjectName,
                source: AccountSession.sourceQR
            )
            let saved = SavedServer(
                serverUrl: mockUrl,
                name: argValue("--ark-mock-server-name") ?? "ARK Demo",
                identity: nil,
                session: session,
                lastOpenedAt: Date().timeIntervalSince1970
            )
            coordinator.servers = [saved]
            coordinator.serverStates[saved.id] = .online
            if argValue("--ark-route") != "server_list" {
                coordinator.activeServer = saved
            }
        } else if let seedUrl = argValue("--ark-seed-server"), !seedUrl.isEmpty, !coordinator.needsPrivacyConsent {
            if coordinator.store.server(matchingUrl: seedUrl) == nil {
                let seeded = SavedServer(
                    serverUrl: seedUrl,
                    name: argValue("--ark-seed-server-name"),
                    identity: nil,
                    session: nil,
                    lastOpenedAt: Date().timeIntervalSince1970
                )
                try? coordinator.store.upsert(seeded)
            }
            coordinator.reloadServers()
            if let existing = coordinator.store.server(matchingUrl: seedUrl), existing.session?.isValid != true {
                coordinator.serverStates[existing.id] = .signedOut
            }
        }
    }
    #endif
}
