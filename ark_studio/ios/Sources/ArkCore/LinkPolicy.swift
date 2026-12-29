// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import Foundation

/// Navigation policy for links opened inside an ARK WebView workspace.
///
/// Mirrors `com.masteryip.arkstudio.data.LinkPolicy` 1:1:
/// - Same-origin `http`/`https` pages stay in the WebView.
/// - Subframe (`!mainFrame`) `http`/`https`, `about:`, and `blob:` loads stay in place.
/// - Main-frame `about:` and `blob:` navigations are blocked.
/// - Other `http`/`https` pages open in the system browser (never inside the signed-in WebView).
/// - `mailto:` opens in a mail app; `file:` displays its readable path.
/// - Every other scheme (`javascript:`, `data:`, `intent:`, custom app schemes) is blocked.
public enum LinkPolicy {
    public enum Action: Equatable, Sendable {
        /// Load in the ARK WebView.
        case stay
        /// Open in the system browser.
        case browser
        /// Open in a mail app.
        case mail
        /// A local `file:` link from the ARK server: display its path.
        case file
        /// Do nothing.
        case block
    }

    public static func decide(_ url: String?, mainFrame: Bool, arkPages: String?...) -> Action {
        decide(url, mainFrame: mainFrame, in: arkPages)
    }

    public static func decide(_ url: String?, mainFrame: Bool, in arkPages: [String?]) -> Action {
        switch scheme(url) {
        case "http", "https":
            if !mainFrame {
                return .stay
            }
            let target = origin(url)
            guard !target.isEmpty else {
                return .block
            }
            for page in arkPages where page != nil {
                if target == origin(page) {
                    return .stay
                }
            }
            return .browser
        case "mailto":
            return .mail
        case "file":
            return .file
        case "about", "blob":
            return mainFrame ? .block : .stay
        default:
            return .block
        }
    }

    /// Lower-case URL scheme, or `""` when the input has none.
    public static func scheme(_ url: String?) -> String {
        guard let url else { return "" }
        let value = url.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let colon = value.firstIndex(of: ":"), colon > value.startIndex else {
            return ""
        }
        let candidate = value[..<colon]
        guard isValidScheme(candidate) else {
            return ""
        }
        return candidate.lowercased()
    }

    /// Canonical `scheme://host[:port]` with default ports dropped, or `""` for non-http(s) URLs.
    public static func origin(_ url: String?) -> String {
        PairingLink.origin(url)
    }

    /// Readable path component of a `file:` URL (e.g. `file:///E:/tasks/X` → `E:/tasks/X`).
    public static func filePath(_ url: String?) -> String {
        guard let url else { return "" }
        let trimmed = url.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return "" }
        if let components = URLComponents(string: trimmed),
           components.scheme?.lowercased() == "file" {
            var path = components.path
            if isWindowsDrivePath(path) {
                path.removeFirst()
            }
            return path
        }
        return stripFileSchemePrefix(trimmed)
    }

    private static func isValidScheme(_ candidate: Substring) -> Bool {
        var scalars = candidate.unicodeScalars.makeIterator()
        guard let first = scalars.next(), isAsciiLetter(first) else {
            return false
        }
        while let scalar = scalars.next() {
            let v = scalar.value
            let isAllowed = isAsciiLetter(scalar)
                || (v >= 48 && v <= 57) // 0-9
                || v == 43 // +
                || v == 45 // -
                || v == 46 // .
            if !isAllowed {
                return false
            }
        }
        return true
    }

    private static func isAsciiLetter(_ scalar: Unicode.Scalar) -> Bool {
        let v = scalar.value
        return (v >= 65 && v <= 90) || (v >= 97 && v <= 122)
    }

    private static func isWindowsDrivePath(_ path: String) -> Bool {
        let scalars = Array(path.unicodeScalars.prefix(3))
        return scalars.count == 3
            && scalars[0].value == 47 // /
            && isAsciiLetter(scalars[1])
            && scalars[2].value == 58 // :
    }

    private static func stripFileSchemePrefix(_ value: String) -> String {
        let lower = value.lowercased()
        guard lower.hasPrefix("file:") else { return value }
        var rest = value.dropFirst(5)
        while rest.hasPrefix("/") {
            rest = rest.dropFirst()
        }
        return "/" + rest
    }
}
