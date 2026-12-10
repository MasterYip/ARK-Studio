// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import Foundation

/// Pure-Swift normalization for ARK server URLs.
///
/// Mirrors `com.masteryip.arkstudio.data.ServerUrl` 1:1: a bare `host:port`
/// receives an `http://` prefix, default ports (80/443) are stripped, and
/// scheme/host casing is canonicalized while preserving path, query, and
/// pairing fragment.
public enum ServerUrl {
    private static let hasSchemeRegex = try! NSRegularExpression(
        pattern: "^[A-Za-z][A-Za-z0-9+.-]*://"
    )
    private static let httpInTextRegex = try! NSRegularExpression(
        pattern: "(?i)https?://[^\\s\"'<>]+"
    )

    /// Returns a canonical http(s) URL, or `nil` when the input is unusable.
    public static func normalize(_ raw: String?) -> String? {
        guard let parsed = parse(raw) else { return nil }
        return parsed.build(includeQueryAndFragment: true)
    }

    /// Removes a pairing fragment while keeping a valid canonical URL.
    public static func withoutFragment(_ raw: String?) -> String? {
        guard let normalized = normalize(raw) else { return nil }
        if let hash = normalized.firstIndex(of: "#") {
            return String(normalized[..<hash])
        }
        return normalized
    }

    /// Stable identity used for de-duplication. Query and fragment are ignored
    /// and a trailing slash is insignificant.
    public static func identity(_ raw: String?) -> String? {
        parse(raw)?.identity()
    }

    public static func sameServer(_ first: String?, _ second: String?) -> Bool {
        guard let a = identity(first), let b = identity(second) else { return false }
        return a == b
    }

    /// Human-readable `host[:port]`, e.g. `192.168.1.20:8891`.
    public static func displayHost(_ raw: String?) -> String {
        parse(raw)?.authority() ?? ""
    }

    /// Friendly default name for a saved server.
    public static func defaultName(_ raw: String?) -> String {
        let host = displayHost(raw)
        return host.isEmpty ? "ARK server" : "ARK \u{00B7} \(host)"
    }

    /// Extracts an http(s) URL from a QR payload (plain URL or embedded inside text/JSON).
    public static func extractFromQr(_ content: String?) -> String? {
        guard let content else { return nil }
        let value = content
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .replacingOccurrences(of: "\\/", with: "/")
        guard !value.isEmpty else { return nil }

        let nsValue = value as NSString
        let range = NSRange(location: 0, length: nsValue.length)
        if let match = httpInTextRegex.firstMatch(in: value, options: [], range: range) {
            let matched = nsValue.substring(with: match.range)
            return normalize(matched)
        }

        let looksLikeHost = value.contains(".")
            || value.contains(":")
            || value.contains("/")
            || value.contains("[")
        return looksLikeHost ? normalize(value) : nil
    }

    // MARK: - Internal parsing

    private struct Authority {
        let host: String
        let port: Int?
    }

    private struct Parsed {
        let scheme: String
        let host: String
        let port: Int?
        let path: String
        let query: String?
        let fragment: String?

        func authority() -> String {
            var value = host.contains(":") ? "[\(host)]" : host
            if let port, !ServerUrl.isDefaultPort(scheme: scheme, port: port) {
                value += ":\(port)"
            }
            return value
        }

        func build(includeQueryAndFragment: Bool) -> String {
            var out = "\(scheme)://\(authority())\(path)"
            if includeQueryAndFragment, let query {
                out += "?\(query)"
            }
            if includeQueryAndFragment, let fragment {
                out += "#\(fragment)"
            }
            return out
        }

        func identity() -> String {
            var trimmed = path
            while trimmed.count > 1 && trimmed.hasSuffix("/") {
                trimmed.removeLast()
            }
            if trimmed == "/" {
                trimmed = ""
            }
            return "\(scheme)://\(authority())\(trimmed)"
        }
    }

    private static func parse(_ raw: String?) -> Parsed? {
        guard let raw else { return nil }
        var value = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !value.isEmpty else { return nil }

        let nsVal = value as NSString
        let fullRange = NSRange(location: 0, length: nsVal.length)
        if hasSchemeRegex.firstMatch(in: value, options: [], range: fullRange) == nil {
            value = "http://\(value)"
        }

        guard let schemeRange = value.range(of: "://") else { return nil }
        let scheme = value[..<schemeRange.lowerBound].lowercased()
        guard scheme == "http" || scheme == "https" else { return nil }

        let afterScheme = String(value[schemeRange.upperBound...])
        let fragment: String?
        let withoutFrag: String
        if let hashIdx = afterScheme.firstIndex(of: "#") {
            withoutFrag = String(afterScheme[..<hashIdx])
            fragment = String(afterScheme[afterScheme.index(after: hashIdx)...])
        } else {
            withoutFrag = afterScheme
            fragment = nil
        }

        let query: String?
        let authorityAndPath: String
        if let qIdx = withoutFrag.firstIndex(of: "?") {
            authorityAndPath = String(withoutFrag[..<qIdx])
            query = String(withoutFrag[withoutFrag.index(after: qIdx)...])
        } else {
            authorityAndPath = withoutFrag
            query = nil
        }

        let rawAuthority: String
        var path: String
        if let slashIdx = authorityAndPath.firstIndex(of: "/") {
            rawAuthority = String(authorityAndPath[..<slashIdx])
            path = String(authorityAndPath[slashIdx...])
        } else {
            rawAuthority = authorityAndPath
            path = "/"
        }

        guard let auth = parseAuthority(rawAuthority) else { return nil }
        let host = stripBrackets(auth.host).lowercased()
        guard !host.isEmpty,
              !host.contains(" "),
              !host.contains("/"),
              !host.contains("\t"),
              !host.contains("\n") else {
            return nil
        }
        if let port = auth.port, (port < 0 || port > 65535) {
            return nil
        }

        if path.isEmpty {
            path = "/"
        } else if !path.hasPrefix("/") {
            path = "/\(path)"
        }

        return Parsed(
            scheme: scheme,
            host: host,
            port: auth.port,
            path: path,
            query: query,
            fragment: fragment
        )
    }

    private static func parseAuthority(_ rawAuthority: String) -> Authority? {
        guard !rawAuthority.isEmpty else { return nil }
        var authority = rawAuthority
        if let atIdx = authority.lastIndex(of: "@") {
            authority = String(authority[authority.index(after: atIdx)...])
        }
        guard !authority.isEmpty else { return nil }

        let host: String
        var port: Int? = nil

        if authority.hasPrefix("[") {
            guard let endIdx = authority.firstIndex(of: "]") else { return nil }
            host = String(authority[...endIdx])
            let rest = String(authority[authority.index(after: endIdx)...])
            if !rest.isEmpty {
                guard rest.hasPrefix(":") else { return nil }
                guard let parsed = parsePort(String(rest.dropFirst())) else { return nil }
                port = parsed
            }
        } else {
            let firstColon = authority.firstIndex(of: ":")
            let lastColon = authority.lastIndex(of: ":")
            if let firstColon, let lastColon, firstColon == lastColon {
                host = String(authority[..<lastColon])
                guard let parsed = parsePort(String(authority[authority.index(after: lastColon)...])) else {
                    return nil
                }
                port = parsed
            } else {
                host = authority
            }
        }

        let stripped = stripBrackets(host)
        guard !stripped.isEmpty, !stripped.contains(" ") else { return nil }
        return Authority(host: stripped, port: port)
    }

    private static func parsePort(_ value: String) -> Int? {
        guard !value.isEmpty else { return nil }
        var result = 0
        for scalar in value.unicodeScalars {
            guard scalar.value >= 48 && scalar.value <= 57 else { return nil }
            result = result * 10 + Int(scalar.value - 48)
            if result > 65535 { return nil }
        }
        return result
    }

    private static func stripBrackets(_ host: String) -> String {
        if host.count >= 2 && host.hasPrefix("[") && host.hasSuffix("]") {
            return String(host.dropFirst().dropLast())
        }
        return host
    }

    private static func isDefaultPort(scheme: String, port: Int) -> Bool {
        (scheme == "http" && port == 80) || (scheme == "https" && port == 443)
    }
}
