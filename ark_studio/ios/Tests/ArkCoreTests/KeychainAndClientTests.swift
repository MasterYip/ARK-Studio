// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import XCTest
@testable import ArkCore

private final class StubURLProtocol: URLProtocol {
    static var handler: ((URLRequest) throws -> (HTTPURLResponse, Data))?

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        guard let handler = Self.handler else {
            client?.urlProtocol(self, didFailWithError: URLError(.badServerResponse))
            return
        }
        do {
            let (response, data) = try handler(request)
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: data)
            client?.urlProtocolDidFinishLoading(self)
        } catch {
            client?.urlProtocol(self, didFailWithError: error)
        }
    }

    override func stopLoading() {}
}

final class KeychainAndClientTests: XCTestCase {
    private func makeMockSession() -> URLSession {
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [StubURLProtocol.self]
        return URLSession(configuration: config)
    }

    func testKeychainStoreUpsertRelinkAndClearAll() throws {
        let store = KeychainStore(backend: InMemoryKeychainBackend())
        XCTAssertNil(store.existingDeviceId())

        let identity = ServerIdentity(serverId: "0123456789abcdefabcd", publicKey: "PUBKEY==")
        let session = AccountSession(
            serverUrl: "https://old-tunnel.trycloudflare.com/",
            token: "arkm_token123",
            user: "alice",
            permission: "full",
            projectId: "prj_1",
            projectName: "Demo",
            source: AccountSession.sourceQR
        )
        let server = SavedServer(
            serverUrl: "https://old-tunnel.trycloudflare.com/",
            name: "Lab",
            identity: identity,
            session: session
        )
        try store.upsert(server)
        XCTAssertEqual(store.listServers().count, 1)
        XCTAssertTrue(session.isValid)

        let moved = try store.relink(
            serverId: identity.serverId,
            newBaseUrl: "https://new-tunnel.trycloudflare.com/",
            verifiedIdentity: identity
        )
        XCTAssertEqual(moved?.serverUrl, "https://new-tunnel.trycloudflare.com/")
        XCTAssertEqual(moved?.session?.serverUrl, "https://new-tunnel.trycloudflare.com/")
        XCTAssertEqual(moved?.session?.token, "arkm_token123")

        let deviceId = store.getOrCreateDeviceId()
        XCTAssertTrue(deviceId.hasPrefix("ios_"))
        XCTAssertEqual(store.existingDeviceId(), deviceId)

        try store.clearAll()
        XCTAssertTrue(store.listServers().isEmpty)
        XCTAssertNil(store.existingDeviceId())
    }

    func testPrivacyConsentStateLifecycle() {
        let suiteName = "ark.test.consent.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suiteName)!
        defer { defaults.removePersistentDomain(forName: suiteName) }

        let consent = PrivacyConsentState(defaults: defaults)
        XCTAssertTrue(consent.isPending)
        consent.accept()
        XCTAssertFalse(consent.isPending)
        XCTAssertEqual(consent.acceptedVersion, PrivacyConsentState.currentVersion)
        consent.revoke()
        XCTAssertTrue(consent.isPending)
    }

    func testWebCookiesAndCloudflareDetection() {
        let session = AccountSession(
            serverUrl: "https://ark.example.com/studio/",
            token: "arkm_secret",
            user: "alice"
        )
        let cookies = ArkApiClient.webCookies(for: session, deviceId: "ios_abc")
        XCTAssertEqual(cookies.count, 2)
        let authCookie = cookies.first { $0.name == "ark_mobile" }
        XCTAssertEqual(authCookie?.value, "arkm_secret")
        XCTAssertEqual(authCookie?.path, "/studio/")
        XCTAssertEqual(authCookie?.isSecure, true)
        XCTAssertEqual(authCookie?.isHTTPOnly, true)

        XCTAssertTrue(ArkApiClient.cloudflareDown(status: 530, serverHeader: nil, body: "Error 1033"))
        XCTAssertTrue(ArkApiClient.cloudflareDown(status: 502, serverHeader: "cloudflare", body: "<html>Bad Gateway</html>"))
        XCTAssertFalse(ArkApiClient.cloudflareDown(status: 500, serverHeader: "ark", body: "{\"error\":\"boom\"}"))
    }

    func testClaimPending202AndLoginWireFormat() async throws {
        StubURLProtocol.handler = { req in
            let url = req.url!
            if url.path == "/api/mobile/pair/claim" {
                let payload = """
                {"pending":true,"claim_id":"c_1","claim_secret":"s_1","confirm_code":"482910","expires_in":120}
                """.data(using: .utf8)!
                let resp = HTTPURLResponse(url: url, statusCode: 202, httpVersion: nil, headerFields: nil)!
                return (resp, payload)
            }
            if url.path == "/api/mobile/login" {
                let payload = """
                {"mobile_token":"arkm_live","user":"bob","permission":"read_only","project_id":"p1","project":"Core"}
                """.data(using: .utf8)!
                let resp = HTTPURLResponse(url: url, statusCode: 200, httpVersion: nil, headerFields: nil)!
                return (resp, payload)
            }
            let resp = HTTPURLResponse(url: url, statusCode: 404, httpVersion: nil, headerFields: nil)!
            return (resp, Data())
        }

        let client = ArkApiClient(
            baseUrl: "https://a-b.trycloudflare.com/",
            deviceId: "ios_dev1",
            session: makeMockSession()
        )
        let outcome = try await client.claim(code: "arkp_code", deviceName: "iPhone")
        guard case .pending(let pending) = outcome else {
            return XCTFail("Expected pending 202 outcome")
        }
        XCTAssertEqual(pending.claimId, "c_1")
        XCTAssertEqual(pending.confirmCode, "482910")

        let loggedIn = try await client.login(username: "bob", password: "pw", readOnly: true, deviceName: "iPhone")
        XCTAssertEqual(loggedIn.token, "arkm_live")
        XCTAssertEqual(loggedIn.user, "bob")
        XCTAssertTrue(loggedIn.isReadOnly)
        XCTAssertEqual(loggedIn.source, AccountSession.sourcePassword)
    }
}
