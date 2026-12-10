// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import Foundation
#if canImport(CryptoKit)
import CryptoKit
#endif
#if canImport(Security)
import Security
#endif

/// Cryptographic server identity verification for `GET /api/mobile/identity?nonce=…`.
///
/// Each ARK server generates a long-lived ECDSA P-256 key pair
/// (`ark_studio/server/internal/mobile/identity.go`). When the iOS app pairs,
/// it pins `server_id` (first 20 lowercase hex digits of SHA-256(SPKI DER)) and
/// `public_key` (standard Base64 SPKI DER). Before migrating a device token to a
/// restarted Cloudflare Quick Tunnel URL, the new address must sign a fresh nonce.
public struct ServerIdentity: Equatable, Codable, Sendable {
    public static let context = "ark-server-identity/1"
    public static let algorithm = "ECDSA-P256-SHA256"

    private static let nonceRegex = try! NSRegularExpression(pattern: "^[A-Za-z0-9_-]{16,128}$")
    private static let serverIdRegex = try! NSRegularExpression(pattern: "^[0-9a-f]{20}$")

    public enum Problem: String, Equatable, Sendable {
        case none
        case malformed
        case wrongHost
        case wrongNonce
        case wrongKey
        case wrongServer
        case badSignature
    }

    public struct Check: Equatable, Sendable {
        public let identity: ServerIdentity?
        public let problem: Problem
        public let tunnel: Bool

        public var ok: Bool { problem == .none }

        public init(identity: ServerIdentity?, problem: Problem, tunnel: Bool = false) {
            self.identity = identity
            self.problem = problem
            self.tunnel = tunnel
        }
    }

    public struct Answer: Decodable, Sendable {
        public let ok: Bool?
        public let serverId: String?
        public let publicKey: String?
        public let algorithm: String?
        public let context: String?
        public let host: String?
        public let nonce: String?
        public let signature: String?
        public let tunnel: Bool?

        enum CodingKeys: String, CodingKey {
            case ok
            case serverId = "server_id"
            case publicKey = "public_key"
            case algorithm
            case context
            case host
            case nonce
            case signature
            case tunnel
        }

        public init(
            ok: Bool? = true,
            serverId: String?,
            publicKey: String?,
            algorithm: String? = ServerIdentity.algorithm,
            context: String? = ServerIdentity.context,
            host: String?,
            nonce: String?,
            signature: String?,
            tunnel: Bool? = false
        ) {
            self.ok = ok
            self.serverId = serverId
            self.publicKey = publicKey
            self.algorithm = algorithm
            self.context = context
            self.host = host
            self.nonce = nonce
            self.signature = signature
            self.tunnel = tunnel
        }
    }

    public let serverId: String
    public let publicKey: String

    public init(serverId: String, publicKey: String) {
        self.serverId = serverId
        self.publicKey = publicKey
    }

    /// Generates a cryptographically random 32-character URL-safe base64 nonce.
    public static func newNonce() -> String {
        var bytes = [UInt8](repeating: 0, count: 24)
        #if canImport(Security)
        let status = SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes)
        if status != errSecSuccess {
            for i in 0..<bytes.count {
                bytes[i] = UInt8.random(in: 0...255)
            }
        }
        #else
        for i in 0..<bytes.count {
            bytes[i] = UInt8.random(in: 0...255)
        }
        #endif
        return Data(bytes)
            .base64EncodedString()
            .replacingOccurrences(of: "+", with: "-")
            .replacingOccurrences(of: "/", with: "_")
            .replacingOccurrences(of: "=", with: "")
    }

    public static func validNonce(_ nonce: String?) -> Bool {
        guard let nonce else { return false }
        let ns = nonce as NSString
        return nonceRegex.firstMatch(in: nonce, options: [], range: NSRange(location: 0, length: ns.length)) != nil
    }

    public static func validServerId(_ id: String?) -> Bool {
        guard let id else { return false }
        let ns = id as NSString
        return serverIdRegex.firstMatch(in: id, options: [], range: NSRange(location: 0, length: ns.length)) != nil
    }

    /// Canonical signed UTF-8 message: `context\nserverId\nhost\nnonce`.
    public static func message(serverId: String, host: String, nonce: String) -> Data {
        Data("\(context)\n\(serverId)\n\(host)\n\(nonce)".utf8)
    }

    /// First 20 lowercase hex digits of `SHA-256(publicKeyDer)`.
    public static func serverIdFor(publicKeyDer: Data) -> String {
        #if canImport(CryptoKit)
        let digest = SHA256.hash(data: publicKeyDer)
        let hex = digest.map { String(format: "%02x", $0) }.joined()
        return String(hex.prefix(20))
        #else
        fatalError("CryptoKit is required on Apple platforms")
        #endif
    }

    /// Verifies an ASN.1 DER ECDSA-P256-SHA256 signature against a SPKI DER public key.
    public static func verify(
        publicKey: String,
        serverId: String,
        host: String,
        nonce: String,
        signature: String
    ) -> Bool {
        #if canImport(CryptoKit)
        guard let keyDer = Data(base64Encoded: publicKey),
              let sigDer = Data(base64Encoded: signature) else {
            return false
        }
        guard serverIdFor(publicKeyDer: keyDer) == serverId else {
            return false
        }
        do {
            let key = try P256.Signing.PublicKey(derRepresentation: keyDer)
            let sig = try P256.Signing.ECDSASignature(derRepresentation: sigDer)
            let msg = message(serverId: serverId, host: host, nonce: nonce)
            return key.isValidSignature(sig, for: msg)
        } catch {
            return false
        }
        #else
        return false
        #endif
    }

    /// Lowercase host of a URL (or `""` if missing/invalid), with IPv6 brackets stripped.
    public static func hostOf(_ url: String) -> String {
        let trimmed = url.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty,
              let components = URLComponents(string: trimmed),
              var host = components.host else {
            return ""
        }
        host = host.lowercased()
        if host.hasPrefix("[") && host.hasSuffix("]") {
            host = String(host.dropFirst().dropLast())
        }
        return host
    }

    /// Verifies a server identity answer against an expected URL, nonce, and optional pinned server key.
    public static func check(
        baseUrl: String,
        nonce: String,
        serverId: String?,
        publicKey: String?,
        host: String?,
        echoedNonce: String?,
        signature: String?,
        storedId: String? = nil,
        storedKey: String? = nil,
        tunnel: Bool = false
    ) -> Check {
        guard let serverId, validServerId(serverId),
              let publicKey, !publicKey.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
              let signature, !signature.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
              validNonce(nonce) else {
            return Check(identity: nil, problem: .malformed, tunnel: tunnel)
        }

        let expectedHost = hostOf(baseUrl)
        let actualHost = (host ?? "").lowercased()
        guard !expectedHost.isEmpty, expectedHost == actualHost else {
            return Check(identity: nil, problem: .wrongHost, tunnel: tunnel)
        }

        guard nonce == echoedNonce else {
            return Check(identity: nil, problem: .wrongNonce, tunnel: tunnel)
        }

        if let storedId, !storedId.isEmpty, storedId != serverId {
            return Check(identity: nil, problem: .wrongServer, tunnel: tunnel)
        }

        if let storedKey, !storedKey.isEmpty, !sameKey(storedKey, publicKey) {
            return Check(identity: nil, problem: .wrongKey, tunnel: tunnel)
        }

        let keyToUse = (storedKey?.isEmpty == false) ? storedKey! : publicKey
        guard verify(
            publicKey: keyToUse,
            serverId: serverId,
            host: expectedHost,
            nonce: nonce,
            signature: signature
        ) else {
            return Check(identity: nil, problem: .badSignature, tunnel: tunnel)
        }

        return Check(
            identity: ServerIdentity(serverId: serverId, publicKey: keyToUse),
            problem: .none,
            tunnel: tunnel
        )
    }

    public static func check(
        baseUrl: String,
        nonce: String,
        answer: Answer,
        storedId: String? = nil,
        storedKey: String? = nil
    ) -> Check {
        check(
            baseUrl: baseUrl,
            nonce: nonce,
            serverId: answer.serverId,
            publicKey: answer.publicKey,
            host: answer.host,
            echoedNonce: answer.nonce,
            signature: answer.signature,
            storedId: storedId,
            storedKey: storedKey,
            tunnel: answer.tunnel ?? false
        )
    }

    private static func sameKey(_ a: String, _ b: String) -> Bool {
        guard let dataA = Data(base64Encoded: a),
              let dataB = Data(base64Encoded: b) else {
            return false
        }
        return constantTimeEquals(dataA, dataB)
    }

    private static func constantTimeEquals(_ a: Data, _ b: Data) -> Bool {
        guard a.count == b.count else { return false }
        var diff: UInt8 = 0
        for (x, y) in zip(a, b) {
            diff |= x ^ y
        }
        return diff == 0
    }
}
