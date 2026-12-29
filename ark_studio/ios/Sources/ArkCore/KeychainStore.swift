// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import Foundation
#if canImport(Security)
import Security
#endif

/// Signed-in device session on one ARK server.
/// Holds the device token (`arkm_…`) and display metadata; passwords are never stored.
public struct AccountSession: Codable, Equatable, Sendable {
    public static let sourceQR = "qr"
    public static let sourcePassword = "password"

    public let serverUrl: String
    public let token: String
    public let user: String
    public let permission: String
    public let projectAccess: String
    public let projectId: String
    public let projectName: String
    public let source: String
    public let signedInAt: TimeInterval

    public init(
        serverUrl: String,
        token: String,
        user: String = "",
        permission: String = "full",
        projectId: String = "",
        projectName: String = "",
        source: String = AccountSession.sourceQR,
        signedInAt: TimeInterval = Date().timeIntervalSince1970,
        projectAccess: String = ""
    ) {
        self.serverUrl = serverUrl
        self.token = token
        self.user = user
        self.permission = (permission == "read_only") ? "read_only" : "full"
        self.projectId = projectId
        self.projectName = projectName
        self.source = (source == AccountSession.sourcePassword)
            ? AccountSession.sourcePassword
            : AccountSession.sourceQR
        self.signedInAt = signedInAt
        self.projectAccess = projectAccess
    }

    public var isReadOnly: Bool {
        permission == "read_only" || projectAccess == "read"
    }

    public var isValid: Bool {
        token.hasPrefix("arkm_") && !serverUrl.isEmpty
    }

    public func withStatus(
        user newUser: String?,
        permission newPermission: String?,
        projectId newProjectId: String?,
        projectName newProjectName: String?,
        access newAccess: String?
    ) -> AccountSession {
        let resolvedProjectId = (newProjectId?.isEmpty == false) ? newProjectId! : projectId
        let resolvedAccess: String
        if let newAccess {
            resolvedAccess = newAccess
        } else if newProjectId == nil || newProjectId?.isEmpty == true || newProjectId == projectId {
            resolvedAccess = projectAccess
        } else {
            resolvedAccess = ""
        }
        return AccountSession(
            serverUrl: serverUrl,
            token: token,
            user: (newUser?.isEmpty == false) ? newUser! : user,
            permission: (newPermission?.isEmpty == false) ? newPermission! : permission,
            projectId: resolvedProjectId,
            projectName: (newProjectName?.isEmpty == false) ? newProjectName! : projectName,
            source: source,
            signedInAt: signedInAt,
            projectAccess: resolvedAccess
        )
    }

    public func withServer(_ newServerUrl: String) -> AccountSession {
        AccountSession(
            serverUrl: newServerUrl,
            token: token,
            user: user,
            permission: permission,
            projectId: projectId,
            projectName: projectName,
            source: source,
            signedInAt: signedInAt,
            projectAccess: projectAccess
        )
    }
}

/// A saved ARK server record stored locally alongside its pinned P-256 identity and session.
public struct SavedServer: Codable, Equatable, Identifiable, Sendable {
    public var id: String {
        ServerUrl.identity(serverUrl) ?? serverUrl
    }

    public var serverUrl: String
    public var name: String
    public var identity: ServerIdentity?
    public var session: AccountSession?
    public var lastOpenedAt: TimeInterval

    public init(
        serverUrl: String,
        name: String? = nil,
        identity: ServerIdentity? = nil,
        session: AccountSession? = nil,
        lastOpenedAt: TimeInterval = Date().timeIntervalSince1970
    ) {
        let canonical = ServerUrl.withoutFragment(serverUrl) ?? serverUrl
        self.serverUrl = canonical.hasSuffix("/") ? canonical : "\(canonical)/"
        self.name = (name?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty == false)
            ? name!
            : ServerUrl.defaultName(self.serverUrl)
        self.identity = identity
        self.session = session
        self.lastOpenedAt = lastOpenedAt
    }

    public var displayHost: String {
        ServerUrl.displayHost(serverUrl)
    }

    public var isQuickTunnel: Bool {
        PairingLink.isQuickTunnel(serverUrl)
    }
}

/// Abstraction over iOS Keychain for deterministic unit testing.
public protocol KeychainBackend: Sendable {
    func read(service: String, account: String) throws -> Data?
    func write(_ data: Data, service: String, account: String) throws
    func delete(service: String, account: String) throws
    func deleteAll(service: String) throws
}

public enum KeychainError: Error, Equatable, Sendable {
    case unexpectedStatus(Int32)
    case encodingFailed
}

#if canImport(Security)
/// Hardware-backed local-only Apple Keychain backend (`ThisDeviceOnly`, never synced to iCloud).
public final class AppleKeychainBackend: KeychainBackend, @unchecked Sendable {
    public init() {}

    public func read(service: String, account: String) throws -> Data? {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
            kSecReturnData as String: true,
            kSecMatchLimit as String: kSecMatchLimitOne,
        ]
        var result: AnyObject?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        if status == errSecItemNotFound {
            return nil
        }
        guard status == errSecSuccess else {
            throw KeychainError.unexpectedStatus(status)
        }
        return result as? Data
    }

    public func write(_ data: Data, service: String, account: String) throws {
        let baseQuery: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
        ]
        let attributes: [String: Any] = [
            kSecValueData as String: data,
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
        ]
        let updateStatus = SecItemUpdate(baseQuery as CFDictionary, attributes as CFDictionary)
        if updateStatus == errSecSuccess {
            return
        }
        if updateStatus != errSecItemNotFound {
            throw KeychainError.unexpectedStatus(updateStatus)
        }
        var addQuery = baseQuery
        addQuery[kSecValueData as String] = data
        addQuery[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        let addStatus = SecItemAdd(addQuery as CFDictionary, nil)
        guard addStatus == errSecSuccess else {
            throw KeychainError.unexpectedStatus(addStatus)
        }
    }

    public func delete(service: String, account: String) throws {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
        ]
        let status = SecItemDelete(query as CFDictionary)
        if status != errSecSuccess && status != errSecItemNotFound {
            throw KeychainError.unexpectedStatus(status)
        }
    }

    public func deleteAll(service: String) throws {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
        ]
        let status = SecItemDelete(query as CFDictionary)
        if status != errSecSuccess && status != errSecItemNotFound {
            throw KeychainError.unexpectedStatus(status)
        }
    }
}
#endif

/// In-memory Keychain backend for unit tests and SwiftUI previews.
public final class InMemoryKeychainBackend: KeychainBackend, @unchecked Sendable {
    private let lock = NSLock()
    private var storage: [String: [String: Data]] = [:]

    public init() {}

    public func read(service: String, account: String) throws -> Data? {
        lock.lock()
        defer { lock.unlock() }
        return storage[service]?[account]
    }

    public func write(_ data: Data, service: String, account: String) throws {
        lock.lock()
        defer { lock.unlock() }
        var bucket = storage[service] ?? [:]
        bucket[account] = data
        storage[service] = bucket
    }

    public func delete(service: String, account: String) throws {
        lock.lock()
        defer { lock.unlock() }
        storage[service]?.removeValue(forKey: account)
    }

    public func deleteAll(service: String) throws {
        lock.lock()
        defer { lock.unlock() }
        storage.removeValue(forKey: service)
    }
}

/// First-launch Privacy Policy & Terms of Service consent gate.
/// No network calls or random device IDs are created before consent is granted.
public final class PrivacyConsentState: @unchecked Sendable {
    public static let currentVersion = 1
    private static let versionKey = "ark.privacy_consent.accepted_version"
    private static let acceptedAtKey = "ark.privacy_consent.accepted_at"

    private let defaults: UserDefaults

    public init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
    }

    public var acceptedVersion: Int {
        defaults.integer(forKey: Self.versionKey)
    }

    public var isPending: Bool {
        Self.needsConsent(required: true, acceptedVersion: acceptedVersion, currentVersion: Self.currentVersion)
    }

    public static func needsConsent(required: Bool, acceptedVersion: Int, currentVersion: Int) -> Bool {
        required && acceptedVersion < currentVersion
    }

    public func accept(now: Date = Date()) {
        defaults.set(Self.currentVersion, forKey: Self.versionKey)
        defaults.set(now.timeIntervalSince1970, forKey: Self.acceptedAtKey)
    }

    public func revoke() {
        defaults.removeObject(forKey: Self.versionKey)
        defaults.removeObject(forKey: Self.acceptedAtKey)
    }
}

/// High-level encrypted store for saved servers, device tokens, pinned P-256 keys,
/// and an app-scoped random device identifier (no IDFA/IDFV tracking).
public final class KeychainStore: @unchecked Sendable {
    public static let defaultService = "com.masteryip.arkstudio.keychain"
    private static let serversAccount = "saved_servers_v1"
    private static let deviceIdAccount = "app_device_id_v1"

    private let service: String
    private let backend: KeychainBackend
    private let lock = NSLock()
    private let encoder = JSONEncoder()
    private let decoder = JSONDecoder()

    public init(service: String = KeychainStore.defaultService, backend: KeychainBackend) {
        self.service = service
        self.backend = backend
    }

    #if canImport(Security)
    public convenience init(service: String = KeychainStore.defaultService) {
        self.init(service: service, backend: AppleKeychainBackend())
    }
    #endif

    /// Loads all saved servers sorted by most recently opened first.
    public func listServers() -> [SavedServer] {
        lock.lock()
        defer { lock.unlock() }
        return loadUnlocked().sorted { $0.lastOpenedAt > $1.lastOpenedAt }
    }

    public func server(matchingUrl url: String) -> SavedServer? {
        guard let targetId = ServerUrl.identity(url) else { return nil }
        return listServers().first { $0.id == targetId }
    }

    public func server(matchingServerId serverId: String) -> SavedServer? {
        guard !serverId.isEmpty else { return nil }
        return listServers().first { $0.identity?.serverId == serverId }
    }

    /// Inserts or updates a server (matched by canonical URL identity or pinned `serverId`),
    /// removing any duplicate entries that match either key.
    public func upsert(_ server: SavedServer) throws {
        lock.lock()
        defer { lock.unlock() }
        var all = loadUnlocked()
        let matches = all.indices.filter { idx in
            let existing = all[idx]
            return existing.id == server.id
                || (server.identity != nil && existing.identity?.serverId == server.identity?.serverId)
        }
        if let first = matches.first {
            all[first] = server
            for extra in matches.dropFirst().reversed() {
                all.remove(at: extra)
            }
        } else {
            all.append(server)
        }
        try saveUnlocked(all)
    }

    /// Moves an existing server and its session token to a verified new Quick Tunnel URL,
    /// removing any duplicate `serverId` entries or stale records already occupying that URL.
    @discardableResult
    public func relink(serverId: String, newBaseUrl: String, verifiedIdentity: ServerIdentity) throws -> SavedServer? {
        lock.lock()
        defer { lock.unlock() }
        var all = loadUnlocked()
        guard let first = all.firstIndex(where: { $0.identity?.serverId == serverId }) else {
            return nil
        }
        let canonical = ServerUrl.withoutFragment(newBaseUrl) ?? newBaseUrl
        let normalized = canonical.hasSuffix("/") ? canonical : "\(canonical)/"
        let newUrlId = ServerUrl.identity(normalized) ?? normalized
        var updated = all[first]
        updated.serverUrl = normalized
        updated.identity = verifiedIdentity
        updated.session = updated.session?.withServer(normalized)
        updated.lastOpenedAt = Date().timeIntervalSince1970
        all[first] = updated
        all = all.enumerated().compactMap { offset, entry in
            if offset == first { return entry }
            if entry.identity?.serverId == serverId || entry.id == newUrlId {
                return nil
            }
            return entry
        }
        try saveUnlocked(all)
        return updated
    }

    public func remove(serverUrl: String) throws {
        lock.lock()
        defer { lock.unlock() }
        guard let targetId = ServerUrl.identity(serverUrl) else { return }
        var all = loadUnlocked()
        all.removeAll { $0.id == targetId }
        try saveUnlocked(all)
    }

    /// App-scoped random device ID (`ark_ios_<uuid>`), created on demand after privacy consent.
    public func getOrCreateDeviceId() -> String {
        lock.lock()
        defer { lock.unlock() }
        if let data = try? backend.read(service: service, account: Self.deviceIdAccount),
           let existing = String(data: data, encoding: .utf8),
           !existing.isEmpty {
            return existing
        }
        let fresh = "ios_" + UUID().uuidString.replacingOccurrences(of: "-", with: "").lowercased()
        if let encoded = fresh.data(using: .utf8) {
            try? backend.write(encoded, service: service, account: Self.deviceIdAccount)
        }
        return fresh
    }

    /// Returns an existing device ID without creating one (safe before consent).
    public func existingDeviceId() -> String? {
        lock.lock()
        defer { lock.unlock() }
        guard let data = try? backend.read(service: service, account: Self.deviceIdAccount),
              let existing = String(data: data, encoding: .utf8),
              !existing.isEmpty else {
            return nil
        }
        return existing
    }

    /// Removes all Keychain entries (saved servers, tokens, pinned keys, and random device ID).
    public func clearAll() throws {
        lock.lock()
        defer { lock.unlock() }
        try backend.deleteAll(service: service)
    }

    // MARK: - Private

    private func loadUnlocked() -> [SavedServer] {
        guard let data = try? backend.read(service: service, account: Self.serversAccount),
              let decoded = try? decoder.decode([SavedServer].self, from: data) else {
            return []
        }
        return decoded
    }

    private func saveUnlocked(_ servers: [SavedServer]) throws {
        let data = try encoder.encode(servers)
        try backend.write(data, service: service, account: Self.serversAccount)
    }
}
