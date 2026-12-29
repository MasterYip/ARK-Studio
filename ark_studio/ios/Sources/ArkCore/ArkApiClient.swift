// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import Foundation

/// Structured ARK API error mirroring `com.masteryip.arkstudio.api.ApiException`.
public struct ApiError: Error, Equatable, LocalizedError, Sendable {
    public static let networkCode = "NETWORK"
    public static let tunnelDownCode = "TUNNEL_DOWN"

    public let status: Int
    public let code: String
    public let message: String
    public let retryAfter: Int

    public init(status: Int, code: String, message: String, retryAfter: Int = 0) {
        self.status = status
        self.code = code.isEmpty ? "error" : code
        self.message = message.isEmpty ? "HTTP \(status)" : message
        self.retryAfter = max(0, retryAfter)
    }

    public var errorDescription: String? { message }

    public var isNetwork: Bool { status == 0 }

    public var isUnreachable: Bool { status == 0 || code == Self.tunnelDownCode }

    public var isSignedOut: Bool {
        status == 401 && (
            code.hasPrefix("MOBILE_TOKEN")
                || code == "AUTH_REQUIRED"
                || code == "PAIRING_REVOKED"
        )
    }

    public var isReadOnly: Bool {
        status == 403 && (code == "MOBILE_READ_ONLY" || code == "PROJECT_FORBIDDEN")
    }
}

/// Pending Cloudflare Tunnel pairing claim (HTTP 202) awaiting desktop confirmation.
public struct PendingClaim: Equatable, Sendable {
    public let claimId: String
    public let claimSecret: String
    public let confirmCode: String
    public let expiresIn: Int
    public let pollAfter: Int

    public init(
        claimId: String,
        claimSecret: String,
        confirmCode: String,
        expiresIn: Int = 0,
        pollAfter: Int = 2
    ) {
        self.claimId = claimId
        self.claimSecret = claimSecret
        self.confirmCode = confirmCode
        self.expiresIn = expiresIn
        self.pollAfter = pollAfter
    }
}

/// Outcome of `POST /api/mobile/pair/claim` or `POST /api/mobile/pair/claim/status`.
public enum ClaimOutcome: Equatable, Sendable {
    case completed(AccountSession)
    case pending(PendingClaim)
}

/// Decoded response of `GET /api/mobile/session`.
public struct SessionStatusPayload: Equatable, Sendable {
    public let authenticated: Bool
    public let user: String?
    public let permission: String?
    public let access: String?
    public let projectId: String?
    public let projectName: String?

    public init(
        authenticated: Bool,
        user: String? = nil,
        permission: String? = nil,
        access: String? = nil,
        projectId: String? = nil,
        projectName: String? = nil
    ) {
        self.authenticated = authenticated
        self.user = user
        self.permission = permission
        self.access = access
        self.projectId = projectId
        self.projectName = projectName
    }

    public func apply(to session: AccountSession) -> AccountSession {
        guard authenticated else { return session }
        return session.withStatus(
            user: user,
            permission: permission,
            projectId: projectId,
            projectName: projectName,
            access: access
        )
    }
}

/// Redirect-blocking delegate so login-gate 302 responses surface as `401 AUTH_REQUIRED`.
private final class NoRedirectDelegate: NSObject, URLSessionTaskDelegate, @unchecked Sendable {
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

/// Minimal zero-dependency JSON client for the ARK Studio Mobile HTTP API.
///
/// Mirrors `com.masteryip.arkstudio.api.ArkClient`:
/// - Carries the device token exclusively in `X-ARK-Mobile-Token` (never in URLs).
/// - Sends no `Origin` or `Referer` header.
/// - Disables HTTP redirect following so web login redirects become `401 AUTH_REQUIRED`.
/// - Detects Cloudflare Tunnel outage pages (`530` / `502` / `504` / `52x` / Error 1033).
public final class ArkApiClient: @unchecked Sendable {
    public static let tokenHeader = "X-ARK-Mobile-Token"
    public static let deviceHeader = "X-ARK-Device"
    public static let userAgent = "ARKStudioiOS/2.5.3"
    /// Fallback Mobile Safari UA used only if `navigator.userAgent` evaluation returns empty.
    public static let fallbackMobileUserAgent = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1 \(userAgent)"

    /// Appends the ARK iOS token to `WKWebView`'s default Mobile Safari UA so
    /// `iPhone`/`iPad`/`Mobile` markers stay intact for server detection and device naming.
    public static func appendUserAgent(_ defaultUA: String) -> String {
        let base = defaultUA.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !base.isEmpty else {
            return fallbackMobileUserAgent
        }
        if base.contains(userAgent) {
            return base
        }
        return "\(base) \(userAgent)"
    }

    public let baseUrl: String
    public let token: String
    public let deviceId: String
    public let expectedProject: String
    public let targetProject: String

    internal let session: URLSession
    private let redirectDelegate = NoRedirectDelegate()

    /// Returns a sibling client pinned to `projectId` (`X-ARK-Project`), reusing the same `URLSession`.
    public func forProject(_ projectId: String) -> ArkApiClient {
        ArkApiClient(
            baseUrl: baseUrl,
            token: token,
            deviceId: deviceId,
            expectedProject: expectedProject,
            targetProject: projectId,
            session: session
        )
    }

    public init(
        baseUrl: String,
        token: String = "",
        deviceId: String = "",
        expectedProject: String = "",
        targetProject: String = "",
        session: URLSession? = nil
    ) {
        self.baseUrl = Self.normalizeBase(baseUrl)
        self.token = token
        self.deviceId = deviceId
        self.expectedProject = expectedProject
        self.targetProject = targetProject
        if let session {
            self.session = session
        } else {
            let config = URLSessionConfiguration.ephemeral
            config.timeoutIntervalForRequest = 15
            config.timeoutIntervalForResource = 30
            config.httpShouldSetCookies = false
            config.httpCookieAcceptPolicy = .never
            self.session = URLSession(configuration: config, delegate: redirectDelegate, delegateQueue: nil)
        }
    }

    /// Base URL with exactly one trailing slash and no query or fragment.
    public static func normalizeBase(_ raw: String) -> String {
        var value = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        if let hash = value.firstIndex(of: "#") {
            value = String(value[..<hash])
        }
        if let q = value.firstIndex(of: "?") {
            value = String(value[..<q])
        }
        while value.hasSuffix("/") {
            value.removeLast()
        }
        return value + "/"
    }

    public func url(for path: String) -> URL? {
        var clean = path
        while clean.hasPrefix("/") {
            clean.removeFirst()
        }
        return URL(string: baseUrl + clean)
    }

    public static func urlEncode(_ value: String) -> String {
        var allowed = CharacterSet.alphanumerics
        allowed.insert(charactersIn: "-._~")
        return value.addingPercentEncoding(withAllowedCharacters: allowed) ?? value
    }

    // MARK: - Sign-in, Pairing, Tunnel Confirmation & Identity

    /// `POST /api/mobile/login`: password in, device token out (password never persisted).
    public func login(
        username: String,
        password: String,
        readOnly: Bool = false,
        deviceName: String? = nil,
        now: TimeInterval = Date().timeIntervalSince1970
    ) async throws -> AccountSession {
        var body: [String: Any] = [
            "username": username.trimmingCharacters(in: .whitespacesAndNewlines),
            "password": password,
            "permission": readOnly ? "read_only" : "full",
        ]
        if let deviceName, !deviceName.isEmpty {
            body["device"] = deviceName
        }
        if !deviceId.isEmpty {
            body["device_id"] = deviceId
        }
        let (_, json) = try await requestJSON(method: "POST", path: "/api/mobile/login", body: body)
        return Self.parseSession(
            serverUrl: baseUrl,
            json: json,
            fallbackSource: AccountSession.sourcePassword,
            now: now
        )
    }

    /// `POST /api/mobile/pair/claim`: one-time QR code in, token or HTTP 202 pending confirmation out.
    public func claim(
        code: String,
        deviceName: String? = nil,
        now: TimeInterval = Date().timeIntervalSince1970
    ) async throws -> ClaimOutcome {
        var body: [String: Any] = [
            "token": code,
        ]
        if let deviceName, !deviceName.isEmpty {
            body["device"] = deviceName
        }
        if !deviceId.isEmpty {
            body["device_id"] = deviceId
        }
        let (_, json) = try await requestJSON(method: "POST", path: "/api/mobile/pair/claim", body: body)
        return Self.parseClaimOutcome(serverUrl: baseUrl, json: json, now: now)
    }

    /// `POST /api/mobile/pair/claim/status`: polls Tunnel 202 confirmation until approved or rejected.
    public func claimStatus(
        code: String,
        claimId: String,
        claimSecret: String,
        now: TimeInterval = Date().timeIntervalSince1970
    ) async throws -> ClaimOutcome {
        let body: [String: Any] = [
            "code": code,
            "claim_id": claimId,
            "claim_secret": claimSecret,
        ]
        let (_, json) = try await requestJSON(method: "POST", path: "/api/mobile/pair/claim/status", body: body)
        return Self.parseClaimOutcome(serverUrl: baseUrl, json: json, now: now)
    }

    /// Withdraws a pending Tunnel pairing claim (`cancel: true`).
    public func cancelClaim(claimId: String, claimSecret: String) async throws {
        let body: [String: Any] = [
            "claim_id": claimId,
            "claim_secret": claimSecret,
            "cancel": true,
        ]
        _ = try await requestJSON(method: "POST", path: "/api/mobile/pair/claim/status", body: body)
    }

    /// `GET /api/mobile/identity?nonce=…` (unauthenticated) for P-256 server key pinning/verification.
    public func identity(nonce: String) async throws -> ServerIdentity.Answer {
        let path = "/api/mobile/identity?nonce=\(Self.urlEncode(nonce))"
        let (_, data) = try await requestData(method: "GET", path: path, body: nil, includeToken: false)
        do {
            return try JSONDecoder().decode(ServerIdentity.Answer.self, from: data)
        } catch {
            throw ApiError(status: 200, code: "MALFORMED_IDENTITY", message: "Invalid identity payload")
        }
    }

    /// `GET /api/mobile/session`: validates device token and fetches active user/project metadata.
    public func sessionStatus() async throws -> SessionStatusPayload {
        let (_, json) = try await requestJSON(method: "GET", path: "/api/mobile/session", body: nil)
        let project = json["project"] as? [String: Any]
        return SessionStatusPayload(
            authenticated: (json["authenticated"] as? Bool) ?? false,
            user: json["user"] as? String,
            permission: json["permission"] as? String,
            access: json["access"] as? String,
            projectId: project?["id"] as? String,
            projectName: project?["name"] as? String
        )
    }

    /// `DELETE /api/mobile/session`: revokes the current device token on the server.
    public func signOut() async throws {
        _ = try await requestJSON(method: "DELETE", path: "/api/mobile/session", body: nil)
    }

    /// `POST /api/mobile/session/project`: switches active project for this device session.
    public func switchProject(projectId: String) async throws -> [String: Any] {
        let (_, json) = try await requestJSON(
            method: "POST",
            path: "/api/mobile/session/project",
            body: ["project_id": projectId]
        )
        return json
    }

    // MARK: - WebView Cookie Helpers

    /// Cookie path derived from a server base URL (matches Android `Accounts.cookiePath`).
    public static func cookiePath(for serverUrl: String) -> String {
        guard let components = URLComponents(string: serverUrl) else { return "/" }
        let path = components.path
        if path.isEmpty { return "/" }
        return path.hasSuffix("/") ? path : "\(path)/"
    }

    /// Builds host-only `HTTPCookie` objects for `WKHTTPCookieStore`:
    /// - `ark_mobile` (HttpOnly, SameSite=Lax, Secure on HTTPS, 1 year)
    /// - `ark_device` (readable by web JS, SameSite=Lax, Secure on HTTPS, 10 years) when `deviceId` is non-empty.
    /// Uses `.originURL` (without `.domain`) so cookies stay host-only and handle bracketed IPv6 origins cleanly.
    public static func webCookies(for session: AccountSession, deviceId: String = "") -> [HTTPCookie] {
        let originString = PairingLink.origin(session.serverUrl)
        guard !originString.isEmpty,
              let originUrl = URL(string: originString),
              let host = originUrl.host,
              !host.isEmpty else {
            return []
        }
        let isHttps = PairingLink.isHttps(session.serverUrl)
        let path = cookiePath(for: session.serverUrl)
        var cookies: [HTTPCookie] = []

        var authProps: [HTTPCookiePropertyKey: Any] = [
            .originURL: originUrl,
            .path: path,
            .name: "ark_mobile",
            .value: session.token,
            .maximumAge: "31536000",
            .sameSitePolicy: HTTPCookieStringPolicy.sameSiteLax,
            HTTPCookiePropertyKey("HttpOnly"): "TRUE",
        ]
        if isHttps {
            authProps[.secure] = "TRUE"
        }
        if let authCookie = HTTPCookie(properties: authProps) {
            cookies.append(authCookie)
        }

        if !deviceId.isEmpty {
            var devProps: [HTTPCookiePropertyKey: Any] = [
                .originURL: originUrl,
                .path: "/",
                .name: "ark_device",
                .value: deviceId,
                .maximumAge: "315360000",
                .sameSitePolicy: HTTPCookieStringPolicy.sameSiteLax,
            ]
            if isHttps {
                devProps[.secure] = "TRUE"
            }
            if let devCookie = HTTPCookie(properties: devProps) {
                cookies.append(devCookie)
            }
        }
        return cookies
    }

    // MARK: - Cloudflare & Error Parsing

    /// Detects Cloudflare outage pages (tunnel stopped / 530 / 502 / 504 / 52x / Error 1033).
    public static func cloudflareDown(status: Int, serverHeader: String?, body: String?) -> Bool {
        guard status >= 400 else { return false }
        let server = (serverHeader ?? "").lowercased()
        let text = (body ?? "").lowercased()
        let isCloudflare = server.contains("cloudflare") || text.contains("cloudflare")
        if status == 530 { return true }
        guard isCloudflare else { return false }
        return status == 502
            || status == 503
            || status == 504
            || (status >= 520 && status <= 527)
            || (status == 404 && (text.contains("error 1033") || text.contains("tunnel")))
            || text.contains("error 1033")
            || text.contains("error code: 1033")
    }

    public static func errorFrom(status: Int, json: [String: Any]?, retryAfterHeader: String?) -> ApiError {
        var code = "HTTP_\(status)"
        var message = "HTTP \(status)"
        if let json {
            if let errObj = json["error"] as? [String: Any] {
                if let c = errObj["code"] as? String, !c.isEmpty { code = c }
                if let m = errObj["message"] as? String, !m.isEmpty { message = m }
            } else if let errStr = json["error"] as? String, !errStr.isEmpty {
                message = errStr
            }
        }
        let retry = retryAfterHeader.flatMap { Int($0.trimmingCharacters(in: .whitespacesAndNewlines)) } ?? 0
        return ApiError(status: status, code: code, message: message, retryAfter: retry)
    }

    public static func parseSession(
        serverUrl: String,
        json: [String: Any],
        fallbackSource: String,
        now: TimeInterval = Date().timeIntervalSince1970
    ) -> AccountSession {
        let user = (json["user"] as? String).flatMap { $0.isEmpty ? nil : $0 }
            ?? (json["mobile_user"] as? String)
            ?? ""
        let source = (json["source"] as? String).flatMap { $0.isEmpty ? nil : $0 } ?? fallbackSource
        let access = (json["access"] as? String)
            ?? (json["account_permission"] as? String)
            ?? ""
        return AccountSession(
            serverUrl: normalizeBase(serverUrl),
            token: (json["mobile_token"] as? String) ?? "",
            user: user,
            permission: (json["permission"] as? String) ?? "full",
            projectId: (json["project_id"] as? String) ?? "",
            projectName: (json["project"] as? String) ?? "",
            source: source,
            signedInAt: now,
            projectAccess: access
        )
    }

    public static func parseClaimOutcome(
        serverUrl: String,
        json: [String: Any],
        now: TimeInterval = Date().timeIntervalSince1970
    ) -> ClaimOutcome {
        let pending = (json["pending"] as? Bool) ?? false
        let token = (json["mobile_token"] as? String) ?? ""
        if pending && token.isEmpty {
            return .pending(
                PendingClaim(
                    claimId: (json["claim_id"] as? String) ?? "",
                    claimSecret: (json["claim_secret"] as? String) ?? "",
                    confirmCode: (json["confirm_code"] as? String) ?? "",
                    expiresIn: intValue(json["expires_in"]) ?? 0,
                    pollAfter: intValue(json["poll_after"]) ?? 2
                )
            )
        }
        return .completed(
            parseSession(
                serverUrl: serverUrl,
                json: json,
                fallbackSource: AccountSession.sourceQR,
                now: now
            )
        )
    }

    private static func intValue(_ raw: Any?) -> Int? {
        if raw is Bool { return nil }
        if let n = raw as? Int { return n }
        if let n = raw as? NSNumber { return n.intValue }
        if let d = raw as? Double { return Int(d) }
        return nil
    }

    // MARK: - Transport

    internal func requestJSON(
        method: String,
        path: String,
        body: [String: Any]?,
        includeToken: Bool = true
    ) async throws -> (Int, [String: Any]) {
        let (status, data) = try await requestData(
            method: method,
            path: path,
            body: body,
            includeToken: includeToken
        )
        guard !data.isEmpty else { return (status, [:]) }
        let parsed = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any]
        return (status, parsed ?? [:])
    }

    internal func requestData(
        method: String,
        path: String,
        body: [String: Any]?,
        includeToken: Bool
    ) async throws -> (Int, Data) {
        guard let targetUrl = url(for: path) else {
            throw ApiError(status: 0, code: ApiError.networkCode, message: "Invalid server URL")
        }
        var req = URLRequest(url: targetUrl)
        req.httpMethod = method
        req.cachePolicy = .reloadIgnoringLocalAndRemoteCacheData
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        req.setValue(Self.userAgent, forHTTPHeaderField: "User-Agent")
        if includeToken && !token.isEmpty {
            req.setValue(token, forHTTPHeaderField: Self.tokenHeader)
        }
        if !expectedProject.isEmpty {
            req.setValue(expectedProject, forHTTPHeaderField: "X-ARK-Expected-Project")
        }
        if !targetProject.isEmpty {
            req.setValue(targetProject, forHTTPHeaderField: "X-ARK-Project")
        }
        if !deviceId.isEmpty {
            req.setValue(deviceId, forHTTPHeaderField: Self.deviceHeader)
        }
        if let body {
            req.setValue("application/json; charset=utf-8", forHTTPHeaderField: "Content-Type")
            req.httpBody = try JSONSerialization.data(withJSONObject: body)
        }

        let data: Data
        let response: URLResponse
        do {
            (data, response) = try await session.data(for: req)
        } catch {
            throw ApiError(status: 0, code: ApiError.networkCode, message: error.localizedDescription)
        }

        guard let http = response as? HTTPURLResponse else {
            throw ApiError(status: 0, code: ApiError.networkCode, message: "Invalid HTTP response")
        }

        let status = http.statusCode
        if status >= 300 && status < 400 {
            throw ApiError(status: 401, code: "AUTH_REQUIRED", message: "Sign in again.")
        }

        let text = String(data: data, encoding: .utf8) ?? ""
        let json = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any]

        if json == nil && Self.cloudflareDown(
            status: status,
            serverHeader: http.value(forHTTPHeaderField: "Server"),
            body: text
        ) {
            throw ApiError(
                status: status,
                code: ApiError.tunnelDownCode,
                message: "Cloudflare could not reach this server (HTTP \(status))."
            )
        }

        if status >= 400 {
            throw Self.errorFrom(
                status: status,
                json: json,
                retryAfterHeader: http.value(forHTTPHeaderField: "Retry-After")
            )
        }

        return (status, data)
    }
}
