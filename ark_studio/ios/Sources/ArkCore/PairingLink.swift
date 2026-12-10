// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import Foundation

/// A scanned ARK QR payload: the normalized server base URL plus an optional
/// one-time `#pair=<code>` or Cloudflare Quick Tunnel `#relink=<server id>`.
///
/// Mirrors `com.masteryip.arkstudio.data.PairingLink` 1:1.
public struct PairingLink: Equatable, Sendable {
    public static let quickTunnelSuffix = ".trycloudflare.com"

    private static let pairRegex = try! NSRegularExpression(
        pattern: "(?:^|[#?&/])pair=([A-Za-z0-9_\\-.~%]+)"
    )
    private static let relinkRegex = try! NSRegularExpression(
        pattern: "(?:^|[#?&/])relink=([0-9A-Fa-f]{20})(?![0-9A-Za-z])"
    )
    private static let shortCodeRegex = try! NSRegularExpression(
        pattern: "^[a-z0-9]+(?:-[a-z0-9]+){1,9}$"
    )

    public let baseUrl: String
    /// One-time pairing code (never persisted), or `nil`.
    public let code: String?
    /// 20-hex-digit server ID from `#relink=…`, or `nil`.
    public let relinkId: String?

    public var hasCode: Bool { code != nil }
    public var isRelink: Bool { relinkId != nil }

    public init(baseUrl: String, code: String? = nil, relinkId: String? = nil) {
        self.baseUrl = baseUrl
        self.code = code
        self.relinkId = relinkId
    }

    /// Parses QR text; returns `nil` when it holds no usable http(s) server URL.
    public static func parse(_ qrContent: String?) -> PairingLink? {
        guard let qrContent else { return nil }
        let text = qrContent
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .replacingOccurrences(of: "\\/", with: "/")
        var code: String? = nil
        var relink: String? = nil

        if let hashIdx = text.firstIndex(of: "#") {
            let fragment = String(text[hashIdx...])
            let nsFrag = fragment as NSString
            let range = NSRange(location: 0, length: nsFrag.length)
            if let match = pairRegex.firstMatch(in: fragment, options: [], range: range),
               match.numberOfRanges > 1 {
                let raw = nsFrag.substring(with: match.range(at: 1))
                code = decodeUrlComponent(raw)
            }
            if let match = relinkRegex.firstMatch(in: fragment, options: [], range: range),
               match.numberOfRanges > 1 {
                relink = nsFrag.substring(with: match.range(at: 1)).lowercased()
            }
        }

        guard let url = ServerUrl.extractFromQr(text),
              var base = ServerUrl.withoutFragment(url) else {
            return nil
        }
        if let qIdx = base.firstIndex(of: "?") {
            base = String(base[..<qIdx])
        }
        if !base.hasSuffix("/") {
            base += "/"
        }
        base = quickTunnelHttps(base)
        let cleanCode = (code?.isEmpty == false) ? code : nil
        return PairingLink(baseUrl: base, code: cleanCode, relinkId: relink)
    }

    /// Parses text typed or pasted into the re-link sheet: a re-link or plain URL,
    /// a quick-tunnel host, or a short code (`able-baker-charlie-delta`).
    public static func parseRelinkInput(_ input: String?) -> PairingLink? {
        guard let input else { return nil }
        let text = halfWidth(input).trimmingCharacters(in: .whitespacesAndNewlines)
        if let url = shortCodeUrl(text) {
            return PairingLink(baseUrl: url, code: nil, relinkId: nil)
        }
        guard let link = parse(text) else { return nil }
        if link.hasCode {
            return PairingLink(baseUrl: link.baseUrl, code: nil, relinkId: link.relinkId)
        }
        return link
    }

    /// Converts full-width ASCII characters and Chinese punctuation (`。`, `　`) to ASCII.
    public static func halfWidth(_ text: String) -> String {
        var out = String()
        out.reserveCapacity(text.count)
        for scalar in text.unicodeScalars {
            let v = scalar.value
            if v >= 0xFF01 && v <= 0xFF5E, let mapped = UnicodeScalar(v - 0xFEE0) {
                out.unicodeScalars.append(mapped)
            } else if v == 0x3002 { // 。
                out.append(".")
            } else if v == 0x3000 { // full-width space
                out.append(" ")
            } else {
                out.unicodeScalars.append(scalar)
            }
        }
        return out
    }

    /// Returns `https://<code>.trycloudflare.com/` for a valid short code, else `nil`.
    public static func shortCodeUrl(_ input: String?) -> String? {
        guard let input else { return nil }
        let code = input.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !code.isEmpty, code.count <= 63 else { return nil }
        let nsCode = code as NSString
        let range = NSRange(location: 0, length: nsCode.length)
        guard shortCodeRegex.firstMatch(in: code, options: [], range: range) != nil else {
            return nil
        }
        return "https://\(code)\(quickTunnelSuffix)/"
    }

    /// True for a Cloudflare Quick Tunnel host (`*.trycloudflare.com`).
    public static func isQuickTunnel(_ url: String?) -> Bool {
        let host = ServerIdentity.hostOf(url ?? "")
        return host.hasSuffix(quickTunnelSuffix) && host.count > quickTunnelSuffix.count
    }

    // MARK: - Transport security helpers

    public static func isHttps(_ url: String?) -> Bool {
        guard let url else { return false }
        return url.trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
            .hasPrefix("https://")
    }

    /// True for loopback, RFC1918/CGNAT/link-local IPv4, unique-local/link-local
    /// IPv6, `.local`/`.lan`/`.home.arpa` hostnames, and the emulator host alias.
    public static func isPrivateHost(_ url: String?) -> Bool {
        guard let url else { return false }
        var host = ServerIdentity.hostOf(url)
        guard !host.isEmpty else { return false }
        if host.hasPrefix("[") && host.hasSuffix("]") {
            host = String(host.dropFirst().dropLast())
        }
        if host == "localhost"
            || host.hasSuffix(".local")
            || host.hasSuffix(".lan")
            || host.hasSuffix(".home.arpa")
            || host == "10.0.2.2" {
            return true
        }
        if host.contains(":") {
            return host == "::1"
                || host.hasPrefix("fe80:")
                || host.hasPrefix("fc")
                || host.hasPrefix("fd")
        }
        let parts = host.split(separator: ".", omittingEmptySubsequences: false)
        guard parts.count == 4 else { return false }
        var octets: [Int] = []
        octets.reserveCapacity(4)
        for part in parts {
            guard let n = Int(part), n >= 0 && n <= 255 else { return false }
            octets.append(n)
        }
        let a = octets[0]
        let b = octets[1]
        return a == 10
            || a == 127
            || (a == 172 && b >= 16 && b <= 31)
            || (a == 192 && b == 168)
            || (a == 169 && b == 254)
            || (a == 100 && b >= 64 && b <= 127)
    }

    /// Cleartext HTTP to a non-private internet host.
    public static func isInsecurePublic(_ url: String?) -> Bool {
        !isHttps(url) && !isPrivateHost(url)
    }

    /// Canonical `scheme://host[:port]` origin for same-origin navigation checks.
    public static func origin(_ url: String?) -> String {
        guard let url,
              let components = URLComponents(string: url.trimmingCharacters(in: .whitespacesAndNewlines)),
              let rawScheme = components.scheme?.lowercased(),
              rawScheme == "http" || rawScheme == "https",
              var host = components.host?.lowercased(),
              !host.isEmpty else {
            return ""
        }
        if host.contains(":") && !host.hasPrefix("[") {
            host = "[\(host)]"
        }
        if let port = components.port,
           !((rawScheme == "http" && port == 80) || (rawScheme == "https" && port == 443)) {
            return "\(rawScheme)://\(host):\(port)"
        }
        return "\(rawScheme)://\(host)"
    }

    public static func sameOrigin(_ a: String?, _ b: String?) -> Bool {
        let first = origin(a)
        return !first.isEmpty && first == origin(b)
    }

    // MARK: - Private helpers

    private static func quickTunnelHttps(_ base: String) -> String {
        guard base.hasPrefix("http://"), isQuickTunnel(base) else { return base }
        let rest = String(base.dropFirst("http://".count))
        let authority: String
        let path: String
        if let slash = rest.firstIndex(of: "/") {
            authority = String(rest[..<slash])
            path = String(rest[slash...])
        } else {
            authority = rest
            path = "/"
        }
        let trimmedAuth = authority.hasSuffix(":80") ? String(authority.dropLast(3)) : authority
        return "https://\(trimmedAuth)\(path)"
    }

    private static func decodeUrlComponent(_ value: String) -> String {
        let plusAsSpace = value.replacingOccurrences(of: "+", with: " ")
        return plusAsSpace.removingPercentEncoding ?? value
    }
}
