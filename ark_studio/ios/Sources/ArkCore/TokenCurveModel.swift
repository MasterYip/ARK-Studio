// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import Foundation

/// Pure-Swift port of Android `TokenCurveScale.java` (T-0584 / T-1059 / T-1072):
/// 6-field account-synced `prefs.token_curve` preferences, causal EMA smoothing,
/// `linear|sqrt|log` Y-scale transform, and multi-window token series parsing.
public enum TokenCurveScale {
    public static let mobileScopes: [String] = ["6h", "24h", "3d", "7d"]
    public static let defaultScope = "6h"
    public static let mobileScopesCSV = "6h,24h,3d,7d"
    public static let minCurveLines = 3
    public static let defaultCurveLines = 8
    public static let maxCurveLinesCap = 12

    public enum YScale: String, CaseIterable, Codable, Sendable {
        case linear
        case sqrt
        case log

        public static func parse(_ raw: String?) -> YScale {
            switch raw?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
            case "sqrt": return .sqrt
            case "log": return .log
            default: return .linear
            }
        }
    }

    public enum CurveStyle: String, CaseIterable, Codable, Sendable {
        case monotone
        case linear

        public static func parse(_ raw: String?) -> CurveStyle {
            switch raw?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
            case "linear": return .linear
            default: return .monotone
            }
        }
    }

    public struct CurvePrefs: Equatable, Codable, Sendable {
        public static let `default` = CurvePrefs(
            smoothing: 0.0,
            yScale: .linear,
            curveStyle: .monotone,
            showTotal: true,
            maxLines: defaultCurveLines,
            defaultWindow: defaultScope
        )

        public let smoothing: Double
        public let yScale: YScale
        public let curveStyle: CurveStyle
        public let showTotal: Bool
        public let maxLines: Int
        public let defaultWindow: String

        public init(
            smoothing: Double = 0.0,
            yScale: YScale = .linear,
            curveStyle: CurveStyle = .monotone,
            showTotal: Bool = true,
            maxLines: Int = defaultCurveLines,
            defaultWindow: String = defaultScope
        ) {
            self.smoothing = TokenCurveScale.clampSmoothing(smoothing)
            self.yScale = yScale
            self.curveStyle = curveStyle
            self.showTotal = showTotal
            self.maxLines = max(minCurveLines, min(maxCurveLinesCap, maxLines))
            self.defaultWindow = TokenCurveScale.normalizeScope(defaultWindow)
        }

        public static func parse(from dict: [String: Any]?) -> CurvePrefs {
            guard let dict else { return .default }
            let smoothing = (dict["smoothing"] as? NSNumber)?.doubleValue ?? 0.0
            let yScale = YScale.parse(dict["y_scale"] as? String)
            let curveStyle = CurveStyle.parse(dict["curve_style"] as? String)
            let showTotal = (dict["show_total"] as? Bool) ?? true
            let maxLines = (dict["max_lines"] as? NSNumber)?.intValue ?? defaultCurveLines
            let defaultWindow = (dict["default_window"] as? String) ?? defaultScope
            return CurvePrefs(
                smoothing: smoothing,
                yScale: yScale,
                curveStyle: curveStyle,
                showTotal: showTotal,
                maxLines: maxLines,
                defaultWindow: defaultWindow
            )
        }

        /// Extracts `prefs.token_curve` from `/api/me` or `profile` JSON.
        public static func parse(fromMe payload: [String: Any]?) -> CurvePrefs {
            guard let payload else { return .default }
            let profile = (payload["profile"] as? [String: Any]) ?? payload
            let prefs = (profile["prefs"] as? [String: Any]) ?? profile
            guard let tc = prefs["token_curve"] as? [String: Any] else {
                return .default
            }
            return parse(from: tc)
        }

        public func toJSONObject() -> [String: Any] {
            [
                "smoothing": (smoothing * 100.0).rounded() / 100.0,
                "y_scale": yScale.rawValue,
                "curve_style": curveStyle.rawValue,
                "show_total": showTotal,
                "max_lines": maxLines,
                "default_window": defaultWindow,
            ]
        }

        /// Concise summary matching Android `PulseWindowStore.curvePrefsSummary` (e.g. `线性 · 6h`, `对数 · 平滑 0.5 · 24h`).
        public func summary(isChinese: Bool) -> String {
            var parts: [String] = []
            switch yScale {
            case .linear: parts.append(isChinese ? "线性" : "Linear")
            case .sqrt: parts.append(isChinese ? "平方根" : "Sqrt")
            case .log: parts.append(isChinese ? "对数" : "Log")
            }
            if smoothing > 0.001 {
                let formatted = String(format: "%.2g", smoothing)
                parts.append(isChinese ? "平滑 \(formatted)" : "EMA \(formatted)")
            }
            if curveStyle == .linear {
                parts.append(isChinese ? "折线" : "Polyline")
            }
            if !showTotal {
                parts.append(isChinese ? "无总计" : "No total")
            }
            parts.append(defaultWindow)
            return parts.joined(separator: " · ")
        }
    }

    public struct SeriesLine: Identifiable, Equatable, Sendable {
        public let id: String
        public let label: String
        public let buckets: [Int64]
        public let total: Int64
        public let isTotal: Bool

        public init(id: String, label: String, buckets: [Int64], total: Int64? = nil, isTotal: Bool = false) {
            self.id = id
            self.label = label
            self.buckets = buckets
            self.total = total ?? buckets.reduce(0, +)
            self.isTotal = isTotal
        }
    }

    public struct WindowSeries: Equatable, Sendable {
        public let scope: String
        public let windowLabel: String
        public let bucketCount: Int
        public let totalTokens: Int64
        public let totalBuckets: [Int64]
        public let lines: [SeriesLine]

        public init(
            scope: String,
            windowLabel: String,
            bucketCount: Int,
            totalTokens: Int64,
            totalBuckets: [Int64],
            lines: [SeriesLine]
        ) {
            self.scope = scope
            self.windowLabel = windowLabel
            self.bucketCount = bucketCount
            self.totalTokens = totalTokens
            self.totalBuckets = totalBuckets
            self.lines = lines
        }
    }

    public static func clampSmoothing(_ raw: Double) -> Double {
        raw.isFinite ? max(0.0, min(0.95, raw)) : 0.0
    }

    public static func normalizeScope(_ raw: String?) -> String {
        guard let s = raw?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(),
              mobileScopes.contains(s) else {
            return defaultScope
        }
        return s
    }

    public static func nextScope(after current: String) -> String {
        let norm = normalizeScope(current)
        guard let idx = mobileScopes.firstIndex(of: norm) else { return defaultScope }
        return mobileScopes[(idx + 1) % mobileScopes.count]
    }

    /// Causal EMA smoothing: `s[i] = a*s[i-1] + (1-a)*x[i]`.
    public static func smoothBuckets(_ buckets: [Int64], smoothing: Double) -> [Double] {
        guard !buckets.isEmpty else { return [] }
        let a = clampSmoothing(smoothing)
        var out = [Double](repeating: 0.0, count: buckets.count)
        out[0] = Double(max(0, buckets[0]))
        for i in 1..<buckets.count {
            let x = Double(max(0, buckets[i]))
            out[i] = a <= 0.0 ? x : (a * out[i - 1] + (1.0 - a) * x)
        }
        return out
    }

    /// Maps non-negative token value into `[0, 1]` using `linear|sqrt|log`.
    public static func transformY(_ value: Double, scaleMax: Double, yScale: YScale) -> Double {
        let v = max(0.0, value.isFinite ? value : 0.0)
        let m = max(1.0, scaleMax.isFinite ? scaleMax : 1.0)
        let ratio: Double
        switch yScale {
        case .sqrt: ratio = Foundation.sqrt(v) / Foundation.sqrt(m)
        case .log: ratio = Foundation.log1p(v) / Foundation.log1p(m)
        case .linear: ratio = v / m
        }
        return min(1.0, max(0.0, ratio))
    }

    public static func niceScaleMax(_ rawMax: Double) -> Double {
        guard rawMax > 0, rawMax.isFinite else { return 1000.0 }
        let exp = floor(log10(rawMax))
        let base = pow(10.0, exp)
        let norm = rawMax / base
        let steps: [Double] = [1.0, 1.2, 1.5, 2.0, 2.5, 3.0, 4.0, 5.0, 6.0, 8.0, 10.0]
        for s in steps where s >= norm - 1e-9 {
            return s * base
        }
        return 10.0 * base
    }

    public static func formatTokens(_ value: Int64) -> String {
        let v = Double(max(0, value))
        if v >= 1_000_000_000 { return String(format: "%.1fB", v / 1_000_000_000) }
        if v >= 1_000_000 { return String(format: "%.1fM", v / 1_000_000) }
        if v >= 10_000 { return String(format: "%.0fk", v / 1_000) }
        if v >= 1_000 { return String(format: "%.1fk", v / 1_000) }
        return "\(max(0, value))"
    }

    /// Builds `PATCH /api/me` body for updating or resetting (`nil -> NSNull()`) `prefs.token_curve`.
    public static func patchMePayload(prefs: CurvePrefs?) -> [String: Any] {
        let value: Any = prefs?.toJSONObject() ?? NSNull()
        return ["prefs": ["token_curve": value]]
    }

    /// Parses `pulse` object from `/api/me/board` into per-scope `WindowSeries` dictionary.
    public static func parseWindows(fromPulse pulse: [String: Any]?) -> [String: WindowSeries] {
        guard let pulse else { return [:] }
        var result: [String: WindowSeries] = [:]
        if let windows = pulse["windows"] as? [String: Any] {
            for (rawScope, rawVal) in windows {
                if let wDict = rawVal as? [String: Any] {
                    let scope = normalizeScope(rawScope)
                    result[scope] = parseSingleWindow(scope: scope, dict: wDict)
                }
            }
        }
        if result.isEmpty, pulse["token_series"] != nil || pulse["series"] != nil || pulse["buckets"] != nil {
            let scope = normalizeScope(pulse["window"] as? String ?? pulse["scope"] as? String)
            result[scope] = parseSingleWindow(scope: scope, dict: pulse)
        }
        return result
    }

    private static func parseSingleWindow(scope: String, dict: [String: Any]) -> WindowSeries {
        let windowLabel = (dict["window_label"] as? String) ?? scope
        let seriesRoot = (dict["token_series"] as? [String: Any]) ?? dict
        var parsedLines: [SeriesLine] = []

        let rawList = (seriesRoot["sessions"] as? [[String: Any]])
            ?? (seriesRoot["series"] as? [[String: Any]])
            ?? (seriesRoot["lines"] as? [[String: Any]])
            ?? []

        for (idx, item) in rawList.enumerated() {
            let sid = (item["id"] as? String)
                ?? (item["session_id"] as? String)
                ?? (item["key"] as? String)
                ?? "s_\(idx)"
            let label = (item["label"] as? String)
                ?? (item["name"] as? String)
                ?? (item["title"] as? String)
                ?? sid
            let buckets = parseInt64Array(item["buckets"] ?? item["values"] ?? item["points"])
            let explicitTotal = (item["total"] as? NSNumber)?.int64Value
                ?? (item["tokens"] as? NSNumber)?.int64Value
            parsedLines.append(SeriesLine(id: sid, label: label, buckets: buckets, total: explicitTotal))
        }

        let explicitTotalBuckets = parseInt64Array(seriesRoot["total_buckets"] ?? seriesRoot["totals"] ?? seriesRoot["buckets"])
        let bucketCount = max(
            explicitTotalBuckets.count,
            parsedLines.map(\.buckets.count).max() ?? 0
        )

        let totalBuckets: [Int64]
        if !explicitTotalBuckets.isEmpty {
            totalBuckets = explicitTotalBuckets
        } else if bucketCount > 0 {
            var sums = [Int64](repeating: 0, count: bucketCount)
            for line in parsedLines {
                for i in 0..<min(bucketCount, line.buckets.count) {
                    sums[i] += max(0, line.buckets[i])
                }
            }
            totalBuckets = sums
        } else {
            totalBuckets = []
        }

        let totalTokens = (seriesRoot["total"] as? NSNumber)?.int64Value
            ?? (dict["total_tokens"] as? NSNumber)?.int64Value
            ?? totalBuckets.reduce(0, +)

        parsedLines.sort { $0.total > $1.total }

        return WindowSeries(
            scope: scope,
            windowLabel: windowLabel,
            bucketCount: bucketCount,
            totalTokens: totalTokens,
            totalBuckets: totalBuckets,
            lines: parsedLines
        )
    }

    private static func parseInt64Array(_ raw: Any?) -> [Int64] {
        guard let arr = raw as? [Any] else { return [] }
        return arr.map { elem in
            if let num = elem as? NSNumber { return num.int64Value }
            if let dict = elem as? [String: Any],
               let v = (dict["tokens"] as? NSNumber)?.int64Value
                    ?? (dict["value"] as? NSNumber)?.int64Value
                    ?? (dict["total"] as? NSNumber)?.int64Value {
                return v
            }
            return 0
        }
    }
}
