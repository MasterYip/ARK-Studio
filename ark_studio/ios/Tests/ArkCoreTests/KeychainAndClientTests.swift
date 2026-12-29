// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import XCTest
@testable import ArkCore

private final class StubHandlerBox: @unchecked Sendable {
    private let lock = NSLock()
    func set(_ value: (@Sendable (URLRequest) throws -> (HTTPURLResponse, Data))?) {
        lock.lock()
        handler = value
        lock.unlock()
    }

    func get() -> (@Sendable (URLRequest) throws -> (HTTPURLResponse, Data))? {
        lock.lock()
        defer { lock.unlock() }
        return handler
    }
    private var handler: (@Sendable (URLRequest) throws -> (HTTPURLResponse, Data))?
}

private final class StubURLProtocol: URLProtocol {
    static let handlerBox = StubHandlerBox()

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        guard let handler = Self.handlerBox.get() else {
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

private final class MockNoRedirectDelegate: NSObject, URLSessionTaskDelegate, @unchecked Sendable {
    func urlSession(
        _ session: URLSession,
        task: URLSessionTask,
        willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest,
        completionHandler: @escaping (URLRequest?) -> Void
    ) {
        completionHandler(nil)
    }
}

final class KeychainAndClientTests: XCTestCase {
    private let noRedirectDelegate = MockNoRedirectDelegate()

    override func tearDown() {
        StubURLProtocol.handlerBox.set(nil)
        super.tearDown()
    }

    private func makeMockSession() -> URLSession {
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [StubURLProtocol.self]
        return URLSession(configuration: config, delegate: noRedirectDelegate, delegateQueue: nil)
    }

    private static func jsonResponse(
        _ url: URL,
        status: Int = 200,
        body: String,
        headers: [String: String]? = nil
    ) -> (HTTPURLResponse, Data) {
        let resp = HTTPURLResponse(url: url, statusCode: status, httpVersion: nil, headerFields: headers)!
        return (resp, Data(body.utf8))
    }

    private static func readBody(_ request: URLRequest) -> [String: Any]? {
        let data: Data?
        if let body = request.httpBody {
            data = body
        } else if let stream = request.httpBodyStream {
            stream.open()
            defer { stream.close() }
            var buf = [UInt8](repeating: 0, count: 4096)
            var collected = Data()
            while stream.hasBytesAvailable {
                let n = stream.read(&buf, maxLength: buf.count)
                if n <= 0 { break }
                collected.append(buf, count: n)
            }
            data = collected
        } else {
            data = nil
        }
        guard let data, !data.isEmpty else { return nil }
        return (try? JSONSerialization.jsonObject(with: data)) as? [String: Any]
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

    func testKeychainUpsertAndRelinkDeduplicateCollisions() throws {
        let store = KeychainStore(backend: InMemoryKeychainBackend())
        let idA = ServerIdentity(serverId: "aaaaaaaaaaaaaaaaaaaa", publicKey: "KEYA==")
        let idB = ServerIdentity(serverId: "bbbbbbbbbbbbbbbbbbbb", publicKey: "KEYB==")

        // Seed two separate entries: one matched only by URL, another with serverId A.
        try store.upsert(SavedServer(
            serverUrl: "https://target-tunnel.trycloudflare.com/",
            name: "Stale Target",
            identity: nil,
            session: AccountSession(serverUrl: "https://target-tunnel.trycloudflare.com/", token: "arkm_stale")
        ))
        try store.upsert(SavedServer(
            serverUrl: "https://old-a.trycloudflare.com/",
            name: "Server A",
            identity: idA,
            session: AccountSession(serverUrl: "https://old-a.trycloudflare.com/", token: "arkm_a")
        ))
        XCTAssertEqual(store.listServers().count, 2)

        // Upserting a record matching BOTH the target URL and serverId A collapses both into one.
        try store.upsert(SavedServer(
            serverUrl: "https://target-tunnel.trycloudflare.com/",
            name: "Merged A",
            identity: idA,
            session: AccountSession(serverUrl: "https://target-tunnel.trycloudflare.com/", token: "arkm_merged")
        ))
        XCTAssertEqual(store.listServers().count, 1)
        XCTAssertEqual(store.listServers().first?.name, "Merged A")

        // Relinking serverId B onto the URL occupied by A removes the colliding record.
        try store.upsert(SavedServer(
            serverUrl: "https://old-b.trycloudflare.com/",
            name: "Server B",
            identity: idB,
            session: AccountSession(serverUrl: "https://old-b.trycloudflare.com/", token: "arkm_b")
        ))
        XCTAssertEqual(store.listServers().count, 2)

        let relinked = try store.relink(
            serverId: idB.serverId,
            newBaseUrl: "https://target-tunnel.trycloudflare.com/",
            verifiedIdentity: idB
        )
        XCTAssertEqual(relinked?.identity?.serverId, idB.serverId)
        XCTAssertEqual(store.listServers().count, 1)
        XCTAssertEqual(store.listServers().first?.identity?.serverId, idB.serverId)
        XCTAssertEqual(store.listServers().first?.session?.token, "arkm_b")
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

    func testAppendUserAgentPreservesMobileMarkers() {
        let safari = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1"
        let appended = ArkApiClient.appendUserAgent(safari)
        XCTAssertTrue(appended.contains("iPhone"))
        XCTAssertTrue(appended.contains("Mobile"))
        XCTAssertTrue(appended.hasSuffix(ArkApiClient.userAgent))
        XCTAssertEqual(ArkApiClient.appendUserAgent(appended), appended)

        let fallback = ArkApiClient.appendUserAgent("   ")
        XCTAssertTrue(fallback.contains("iPhone"))
        XCTAssertTrue(fallback.contains("Mobile"))
        XCTAssertTrue(fallback.contains(ArkApiClient.userAgent))
    }

    func testWebCookiesHttpsHttpIPv6AndCloudflareDetection() {
        let httpsSession = AccountSession(
            serverUrl: "https://ark.example.com/studio/",
            token: "arkm_secret",
            user: "alice"
        )
        let httpsCookies = ArkApiClient.webCookies(for: httpsSession, deviceId: "ios_abc")
        XCTAssertEqual(httpsCookies.count, 2)
        let authCookie = httpsCookies.first { $0.name == "ark_mobile" }
        XCTAssertEqual(authCookie?.value, "arkm_secret")
        XCTAssertEqual(authCookie?.path, "/studio/")
        XCTAssertEqual(authCookie?.domain, "ark.example.com")
        XCTAssertEqual(authCookie?.isSecure, true)
        XCTAssertEqual(authCookie?.isHTTPOnly, true)
        XCTAssertEqual(authCookie?.sameSitePolicy, .sameSiteLax)

        let deviceCookie = httpsCookies.first { $0.name == "ark_device" }
        XCTAssertEqual(deviceCookie?.value, "ios_abc")
        XCTAssertEqual(deviceCookie?.path, "/")
        XCTAssertEqual(deviceCookie?.isSecure, true)
        XCTAssertEqual(deviceCookie?.isHTTPOnly, false)
        XCTAssertEqual(deviceCookie?.sameSitePolicy, .sameSiteLax)

        let httpSession = AccountSession(
            serverUrl: "http://192.168.1.20:8890/",
            token: "arkm_lan",
            user: "bob"
        )
        let httpCookies = ArkApiClient.webCookies(for: httpSession, deviceId: "ios_lan")
        XCTAssertEqual(httpCookies.count, 2)
        XCTAssertEqual(httpCookies.first { $0.name == "ark_mobile" }?.isSecure, false)
        XCTAssertEqual(httpCookies.first { $0.name == "ark_device" }?.isSecure, false)
        XCTAssertEqual(httpCookies.first { $0.name == "ark_mobile" }?.domain, "192.168.1.20")

        let ipv6Session = AccountSession(
            serverUrl: "http://[::1]:8891/",
            token: "arkm_v6",
            user: "carol"
        )
        let ipv6Cookies = ArkApiClient.webCookies(for: ipv6Session, deviceId: "ios_v6")
        XCTAssertEqual(ipv6Cookies.count, 2)
        let v6Domain = ipv6Cookies.first { $0.name == "ark_mobile" }?.domain ?? ""
        XCTAssertTrue(v6Domain.contains("::1"))
        XCTAssertFalse(v6Domain.hasPrefix("."))
        XCTAssertEqual(ipv6Cookies.first { $0.name == "ark_mobile" }?.isSecure, false)

        // Cloudflare 52x / 530 / 404-1033 outage detection.
        XCTAssertTrue(ArkApiClient.cloudflareDown(status: 530, serverHeader: nil, body: "Error 1033"))
        XCTAssertTrue(ArkApiClient.cloudflareDown(status: 502, serverHeader: "cloudflare", body: "<html>Bad Gateway</html>"))
        XCTAssertTrue(ArkApiClient.cloudflareDown(status: 522, serverHeader: "Cloudflare", body: "Timed out"))
        XCTAssertTrue(ArkApiClient.cloudflareDown(status: 525, serverHeader: "cloudflare", body: "SSL Handshake Failed"))
        XCTAssertTrue(ArkApiClient.cloudflareDown(status: 404, serverHeader: "cloudflare", body: "Argo Tunnel Error 1033"))
        XCTAssertFalse(ArkApiClient.cloudflareDown(status: 404, serverHeader: "ark", body: "{\"error\":\"not found\"}"))
        XCTAssertFalse(ArkApiClient.cloudflareDown(status: 500, serverHeader: "ark", body: "{\"error\":\"boom\"}"))
    }

    func testClaimPending202AndLoginWireFormat() async throws {
        StubURLProtocol.handlerBox.set { req in
            let url = req.url!
            if url.path == "/api/mobile/pair/claim" {
                return Self.jsonResponse(
                    url,
                    status: 202,
                    body: "{\"pending\":true,\"claim_id\":\"c_1\",\"claim_secret\":\"s_1\",\"confirm_code\":\"482910\",\"expires_in\":120,\"poll_after\":3}"
                )
            }
            if url.path == "/api/mobile/login" {
                XCTAssertNil(req.value(forHTTPHeaderField: "Origin"))
                XCTAssertNil(req.value(forHTTPHeaderField: "Referer"))
                XCTAssertEqual(req.value(forHTTPHeaderField: ArkApiClient.deviceHeader), "ios_dev1")
                return Self.jsonResponse(
                    url,
                    body: "{\"mobile_token\":\"arkm_live\",\"user\":\"bob\",\"permission\":\"read_only\",\"project_id\":\"p1\",\"project\":\"Core\"}"
                )
            }
            return Self.jsonResponse(url, status: 404, body: "")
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
        XCTAssertEqual(pending.expiresIn, 120)
        XCTAssertEqual(pending.pollAfter, 3)

        let loggedIn = try await client.login(username: "bob", password: "pw", readOnly: true, deviceName: "iPhone")
        XCTAssertEqual(loggedIn.token, "arkm_live")
        XCTAssertEqual(loggedIn.user, "bob")
        XCTAssertTrue(loggedIn.isReadOnly)
        XCTAssertEqual(loggedIn.source, AccountSession.sourcePassword)
    }

    func testClaimStatusApprovedPendingRejectedExpiredAndCancelClaim() async throws {
        final class ClaimStubState: @unchecked Sendable {
            private let lock = NSLock()
            private var _mode = "pending"
            private var _cancelled = false

            var mode: String {
                get { lock.lock(); defer { lock.unlock() }; return _mode }
                set { lock.lock(); _mode = newValue; lock.unlock() }
            }

            var cancelled: Bool {
                get { lock.lock(); defer { lock.unlock() }; return _cancelled }
                set { lock.lock(); _cancelled = newValue; lock.unlock() }
            }
        }

        let state = ClaimStubState()
        StubURLProtocol.handlerBox.set { req in
            let url = req.url!
            let body = Self.readBody(req)
            if (body?["cancel"] as? Bool) == true {
                state.cancelled = true
                return Self.jsonResponse(url, body: "{\"cancelled\":true}")
            }
            switch state.mode {
            case "pending":
                return Self.jsonResponse(
                    url,
                    status: 202,
                    body: "{\"pending\":true,\"claim_id\":\"c_1\",\"confirm_code\":\"123456\",\"expires_in\":90,\"poll_after\":2}"
                )
            case "approved":
                return Self.jsonResponse(
                    url,
                    body: "{\"mobile_token\":\"arkm_ok\",\"user\":\"alice\",\"permission\":\"full\",\"project_id\":\"p1\",\"project\":\"Main\"}"
                )
            case "rejected":
                return Self.jsonResponse(
                    url,
                    status: 403,
                    body: "{\"error\":{\"code\":\"PAIRING_REJECTED\",\"message\":\"Declined\"}}"
                )
            default:
                return Self.jsonResponse(
                    url,
                    status: 401,
                    body: "{\"error\":{\"code\":\"PAIRING_CONFIRM_EXPIRED\",\"message\":\"Expired\"}}"
                )
            }
        }

        let client = ArkApiClient(
            baseUrl: "https://a-b.trycloudflare.com/",
            deviceId: "ios_dev1",
            session: makeMockSession()
        )

        if case .pending(let p) = try await client.claimStatus(code: "arkp_1", claimId: "c_1", claimSecret: "sec_1") {
            XCTAssertEqual(p.pollAfter, 2)
        } else {
            return XCTFail("Expected pending status")
        }

        state.mode = "approved"
        if case .completed(let session) = try await client.claimStatus(code: "arkp_1", claimId: "c_1", claimSecret: "sec_1") {
            XCTAssertEqual(session.token, "arkm_ok")
            XCTAssertEqual(session.user, "alice")
        } else {
            return XCTFail("Expected approved session")
        }

        state.mode = "rejected"
        do {
            _ = try await client.claimStatus(code: "arkp_1", claimId: "c_1", claimSecret: "sec_1")
            XCTFail("Expected PAIRING_REJECTED")
        } catch let err as ApiError {
            XCTAssertEqual(err.status, 403)
            XCTAssertEqual(err.code, "PAIRING_REJECTED")
        }

        state.mode = "expired"
        do {
            _ = try await client.claimStatus(code: "arkp_1", claimId: "c_1", claimSecret: "sec_1")
            XCTFail("Expected PAIRING_CONFIRM_EXPIRED")
        } catch let err as ApiError {
            XCTAssertEqual(err.status, 401)
            XCTAssertEqual(err.code, "PAIRING_CONFIRM_EXPIRED")
        }

        try await client.cancelClaim(claimId: "c_1", claimSecret: "sec_1")
        XCTAssertTrue(state.cancelled)
    }

    func testIdentitySessionStatusSwitchProjectSignOutHeadersRedirectAndRetryAfter() async throws {
        StubURLProtocol.handlerBox.set { req in
            let url = req.url!
            switch (req.httpMethod ?? "GET", url.path) {
            case ("GET", "/api/mobile/identity"):
                XCTAssertNil(req.value(forHTTPHeaderField: ArkApiClient.tokenHeader))
                XCTAssertTrue((url.query ?? "").contains("nonce="))
                return Self.jsonResponse(
                    url,
                    body: "{\"ok\":true,\"server_id\":\"0123456789abcdefabcd\",\"public_key\":\"PUB==\",\"host\":\"a-b.trycloudflare.com\",\"nonce\":\"n_1234567890abcdef\",\"signature\":\"SIG==\",\"tunnel\":true}"
                )
            case ("GET", "/api/mobile/session"):
                XCTAssertEqual(req.value(forHTTPHeaderField: ArkApiClient.tokenHeader), "arkm_tok")
                XCTAssertEqual(req.value(forHTTPHeaderField: ArkApiClient.deviceHeader), "ios_d")
                XCTAssertEqual(req.value(forHTTPHeaderField: "X-ARK-Expected-Project"), "exp_p")
                XCTAssertEqual(req.value(forHTTPHeaderField: "X-ARK-Project"), "tgt_p")
                XCTAssertNil(req.value(forHTTPHeaderField: "Origin"))
                XCTAssertNil(req.value(forHTTPHeaderField: "Referer"))
                return Self.jsonResponse(
                    url,
                    body: "{\"authenticated\":true,\"user\":\"dana\",\"permission\":\"full\",\"access\":\"write\",\"project\":{\"id\":\"p2\",\"name\":\"Lab\"}}"
                )
            case ("POST", "/api/mobile/session/project"):
                let body = Self.readBody(req)
                XCTAssertEqual(body?["project_id"] as? String, "p3")
                return Self.jsonResponse(url, body: "{\"ok\":true,\"project_id\":\"p3\"}")
            case ("DELETE", "/api/mobile/session"):
                XCTAssertEqual(req.value(forHTTPHeaderField: ArkApiClient.tokenHeader), "arkm_tok")
                return Self.jsonResponse(url, body: "{\"ok\":true}")
            case ("POST", "/api/mobile/login"):
                return Self.jsonResponse(
                    url,
                    status: 429,
                    body: "{\"error\":{\"code\":\"AUTH_RATE_LIMITED\",\"message\":\"Slow down\"}}",
                    headers: ["Retry-After": "42"]
                )
            default:
                return Self.jsonResponse(url, status: 302, body: "", headers: ["Location": "/login"])
            }
        }

        let client = ArkApiClient(
            baseUrl: "https://a-b.trycloudflare.com/",
            token: "arkm_tok",
            deviceId: "ios_d",
            expectedProject: "exp_p",
            targetProject: "tgt_p",
            session: makeMockSession()
        )

        let idAnswer = try await client.identity(nonce: "n_1234567890abcdef")
        XCTAssertEqual(idAnswer.serverId, "0123456789abcdefabcd")
        XCTAssertEqual(idAnswer.tunnel, true)

        let status = try await client.sessionStatus()
        XCTAssertTrue(status.authenticated)
        XCTAssertEqual(status.user, "dana")
        XCTAssertEqual(status.projectId, "p2")
        XCTAssertEqual(status.projectName, "Lab")

        let switched = try await client.switchProject(projectId: "p3")
        XCTAssertEqual(switched["project_id"] as? String, "p3")

        try await client.signOut()

        do {
            _ = try await client.login(username: "x", password: "y")
            XCTFail("Expected AUTH_RATE_LIMITED")
        } catch let err as ApiError {
            XCTAssertEqual(err.status, 429)
            XCTAssertEqual(err.code, "AUTH_RATE_LIMITED")
            XCTAssertEqual(err.retryAfter, 42)
        }

        // 302 login gate redirect maps to 401 AUTH_REQUIRED.
        do {
            _ = try await client.claim(code: "arkp_redir")
            XCTFail("Expected 302 -> 401 AUTH_REQUIRED")
        } catch let err as ApiError {
            XCTAssertEqual(err.status, 401)
            XCTAssertEqual(err.code, "AUTH_REQUIRED")
            XCTAssertTrue(err.isSignedOut)
        }
    }
}
