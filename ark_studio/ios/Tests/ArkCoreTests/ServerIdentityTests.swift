// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import XCTest
#if canImport(CryptoKit)
import CryptoKit
#endif
@testable import ArkCore

final class ServerIdentityTests: XCTestCase {
    #if canImport(CryptoKit)
    private struct MockServer {
        let privateKey = P256.Signing.PrivateKey()
        let publicKey: String
        let id: String

        init() {
            let der = privateKey.publicKey.derRepresentation
            self.publicKey = der.base64EncodedString()
            self.id = ServerIdentity.serverIdFor(publicKeyDer: der)
        }

        func sign(host: String, nonce: String) throws -> String {
            let msg = ServerIdentity.message(serverId: id, host: host, nonce: nonce)
            let sig = try privateKey.signature(for: msg)
            return sig.derRepresentation.base64EncodedString()
        }

        func answer(host: String, nonce: String, tunnel: Bool = true) throws -> ServerIdentity.Answer {
            ServerIdentity.Answer(
                ok: true,
                serverId: id,
                publicKey: publicKey,
                algorithm: ServerIdentity.algorithm,
                context: ServerIdentity.context,
                host: host,
                nonce: nonce,
                signature: try sign(host: host, nonce: nonce),
                tunnel: tunnel
            )
        }
    }

    func testFirstContactAndStoredKeyVerification() throws {
        let server = MockServer()
        let base = "https://able-baker-charlie-delta.trycloudflare.com/"
        let host = "able-baker-charlie-delta.trycloudflare.com"
        let nonce = ServerIdentity.newNonce()

        XCTAssertEqual(server.id.count, 20)
        XCTAssertTrue(ServerIdentity.validServerId(server.id))
        XCTAssertTrue(ServerIdentity.validNonce(nonce))

        let first = ServerIdentity.check(baseUrl: base, nonce: nonce, answer: try server.answer(host: host, nonce: nonce))
        XCTAssertTrue(first.ok)
        XCTAssertTrue(first.tunnel)
        XCTAssertEqual(first.identity?.serverId, server.id)
        XCTAssertEqual(first.identity?.publicKey, server.publicKey)

        let later = ServerIdentity.check(
            baseUrl: base,
            nonce: nonce,
            answer: try server.answer(host: host, nonce: nonce),
            storedId: server.id,
            storedKey: server.publicKey
        )
        XCTAssertTrue(later.ok)
    }

    func testRefusesWrongHostNonceServerKeyAndSignature() throws {
        let server = MockServer()
        let other = MockServer()
        let base = "https://able-baker-charlie-delta.trycloudflare.com/"
        let host = "able-baker-charlie-delta.trycloudflare.com"
        let nonce = ServerIdentity.newNonce()

        let wrongHost = ServerIdentity.check(
            baseUrl: base,
            nonce: nonce,
            answer: try server.answer(host: "evil.trycloudflare.com", nonce: nonce)
        )
        XCTAssertEqual(wrongHost.problem, .wrongHost)

        let wrongNonce = ServerIdentity.check(
            baseUrl: base,
            nonce: nonce,
            answer: try server.answer(host: host, nonce: ServerIdentity.newNonce())
        )
        XCTAssertEqual(wrongNonce.problem, .wrongNonce)

        let wrongServer = ServerIdentity.check(
            baseUrl: base,
            nonce: nonce,
            answer: try other.answer(host: host, nonce: nonce),
            storedId: server.id,
            storedKey: server.publicKey
        )
        XCTAssertEqual(wrongServer.problem, .wrongServer)

        let wrongKey = ServerIdentity.check(
            baseUrl: base,
            nonce: nonce,
            answer: try server.answer(host: host, nonce: nonce),
            storedId: server.id,
            storedKey: other.publicKey
        )
        XCTAssertEqual(wrongKey.problem, .wrongKey)

        let tampered = ServerIdentity.Answer(
            serverId: server.id,
            publicKey: server.publicKey,
            host: host,
            nonce: nonce,
            signature: Data([0x30, 0x06, 0x02, 0x01, 0x01, 0x02, 0x01, 0x01]).base64EncodedString()
        )
        let badSig = ServerIdentity.check(baseUrl: base, nonce: nonce, answer: tampered)
        XCTAssertEqual(badSig.problem, .badSignature)
    }
    #endif
}
