// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import Foundation

/// Single-source semantic & surface color tokens for ARK Studio iOS, synced 1:1 with
/// `design/color-tokens.json`, Android `ArkTheme.java`, and `ZhihuReviewCardView.zhihu*`.
///
/// Uses pure integer sRGB math with zero UIKit dependency so WCAG AA/AAA contrast
/// guardrails are directly verified in `swift test` (`ArkCoreTests`).
public enum ArkThemeTokens {
    public static let lightSurface: UInt32 = 0xFFFFFFFF
    public static let darkSurface: UInt32 = 0xFF1D2532
    public static let wcagAA: Double = 4.5
    public static let wcagAAA: Double = 7.0

    public enum SemanticRole: String, CaseIterable, Sendable {
        case unread
        case seen
        case warn
        case error
        case ok
        case running
        case info
        case comment
        case assigned
    }

    public struct RoleColors: Equatable, Sendable {
        public let base: UInt32
        public let solid: UInt32
        public let on: UInt32
        public let bg: UInt32
        public let border: UInt32

        public init(base: UInt32, solid: UInt32, on: UInt32, bg: UInt32, border: UInt32) {
            self.base = base
            self.solid = solid
            self.on = on
            self.bg = bg
            self.border = border
        }
    }

    public struct SurfaceTokens: Equatable, Sendable {
        public let canvas: UInt32
        public let surface: UInt32
        public let chrome: UInt32
        public let hairline: UInt32
        public let nestedReplyBg: UInt32
        public let brandBlue: UInt32
        public let blue: UInt32
        public let blueSoft: UInt32
        public let calloutBg: UInt32
        public let title: UInt32
        public let body: UInt32
        public let muted: UInt32
        public let pillBg: UInt32
        public let border: UInt32

        public init(
            canvas: UInt32,
            surface: UInt32,
            chrome: UInt32,
            hairline: UInt32,
            nestedReplyBg: UInt32,
            brandBlue: UInt32,
            blue: UInt32,
            blueSoft: UInt32,
            calloutBg: UInt32,
            title: UInt32,
            body: UInt32,
            muted: UInt32,
            pillBg: UInt32,
            border: UInt32
        ) {
            self.canvas = canvas
            self.surface = surface
            self.chrome = chrome
            self.hairline = hairline
            self.nestedReplyBg = nestedReplyBg
            self.brandBlue = brandBlue
            self.blue = blue
            self.blueSoft = blueSoft
            self.calloutBg = calloutBg
            self.title = title
            self.body = body
            self.muted = muted
            self.pillBg = pillBg
            self.border = border
        }
    }

    // MARK: - Surface palettes (exact match with ZhihuReviewCardView.java & colors.xml)

    public static let lightSurfaces = SurfaceTokens(
        canvas: 0xFFF6F7F9,
        surface: 0xFFFFFFFF,
        chrome: 0xFFFFFFFF,
        hairline: 0xFFECEFF4,
        nestedReplyBg: 0xFFF5F7FA,
        brandBlue: 0xFF2563EB,
        blue: 0xFF2563EB,
        blueSoft: 0xFFE5F1FF,
        calloutBg: 0xFFF0F6FF,
        title: 0xFF1A1D24,
        body: 0xFF3E4552,
        muted: 0xFF7B8598,
        pillBg: 0xFFF0F2F6,
        border: 0xFFE2E8F0
    )

    public static let darkSurfaces = SurfaceTokens(
        canvas: 0xFF0F141C,
        surface: 0xFF1D2532,
        chrome: 0xFF161D28,
        hairline: 0x12FFFFFF,
        nestedReplyBg: 0xFF161E2B,
        brandBlue: 0xFF2563EB,
        blue: 0xFF60A5FA,
        blueSoft: 0xFF172554,
        calloutBg: 0xFF172540,
        title: 0xFFE8EEF6,
        body: 0xFFD2DCE8,
        muted: 0xFF93A2B6,
        pillBg: 0xFF242F40,
        border: 0xFF2B3649
    )

    public static func surfaces(dark: Bool) -> SurfaceTokens {
        dark ? darkSurfaces : lightSurfaces
    }

    // MARK: - Semantic roles (exact match with design/color-tokens.json v1.0.0)

    public static func role(_ role: SemanticRole, dark: Bool) -> RoleColors {
        if dark {
            switch role {
            case .unread:   return RoleColors(base: 0xFFFB923C, solid: 0xFFC25400, on: 0xFFFFFFFF, bg: 0xFF3B200C, border: 0xFF853A08)
            case .seen:     return RoleColors(base: 0xFF93A2B6, solid: 0xFF334155, on: 0xFFF8FAFC, bg: 0xFF232D3D, border: 0xFF3B495E)
            case .warn:     return RoleColors(base: 0xFFF59E0B, solid: 0xFFF59E0B, on: 0xFF1F1300, bg: 0xFF38260A, border: 0xFF78490B)
            case .error:    return RoleColors(base: 0xFFF87171, solid: 0xFFDC2626, on: 0xFFFFFFFF, bg: 0xFF3B151A, border: 0xFF7F1D1D)
            case .ok:       return RoleColors(base: 0xFF34D399, solid: 0xFF34D399, on: 0xFF052E20, bg: 0xFF0D2E24, border: 0xFF155E46)
            case .running:  return RoleColors(base: 0xFF38BDF8, solid: 0xFF38BDF8, on: 0xFF082032, bg: 0xFF0E293D, border: 0xFF155275)
            case .info:     return RoleColors(base: 0xFF60A5FA, solid: 0xFF2563EB, on: 0xFFFFFFFF, bg: 0xFF172554, border: 0xFF1E40AF)
            case .comment:  return RoleColors(base: 0xFFA78BFA, solid: 0xFF7C3AED, on: 0xFFFFFFFF, bg: 0xFF261B47, border: 0xFF5B21B6)
            case .assigned: return RoleColors(base: 0xFF2DD4BF, solid: 0xFF2DD4BF, on: 0xFF042F2E, bg: 0xFF0D2E2E, border: 0xFF115E59)
            }
        } else {
            switch role {
            case .unread:   return RoleColors(base: 0xFFBC5100, solid: 0xFFC25400, on: 0xFFFFFFFF, bg: 0xFFFFF7ED, border: 0xFFF7CBA4)
            case .seen:     return RoleColors(base: 0xFF475569, solid: 0xFF475569, on: 0xFFFFFFFF, bg: 0xFFEEF1F5, border: 0xFFCBD5E1)
            case .warn:     return RoleColors(base: 0xFFB45309, solid: 0xFFB45309, on: 0xFFFFFFFF, bg: 0xFFFEF8E7, border: 0xFFF5D08A)
            case .error:    return RoleColors(base: 0xFFDC2626, solid: 0xFFDC2626, on: 0xFFFFFFFF, bg: 0xFFFFF5F5, border: 0xFFF5B4B4)
            case .ok:       return RoleColors(base: 0xFF15803D, solid: 0xFF15803D, on: 0xFFFFFFFF, bg: 0xFFEEFBF3, border: 0xFF9EE6B8)
            case .running:  return RoleColors(base: 0xFF0369A1, solid: 0xFF0369A1, on: 0xFFFFFFFF, bg: 0xFFEBF7FE, border: 0xFF9FD6F5)
            case .info:     return RoleColors(base: 0xFF2563EB, solid: 0xFF2563EB, on: 0xFFFFFFFF, bg: 0xFFEEF4FF, border: 0xFFB3CDFC)
            case .comment:  return RoleColors(base: 0xFF7C3AED, solid: 0xFF7C3AED, on: 0xFFFFFFFF, bg: 0xFFF5EFFF, border: 0xFFD2B6FA)
            case .assigned: return RoleColors(base: 0xFF0F766E, solid: 0xFF0F766E, on: 0xFFFFFFFF, bg: 0xFFEBFBF8, border: 0xFF8BE5D3)
            }
        }
    }

    /// Series palette for Token Curve & Roadmap lanes (matches Android `TokenCurveView` / `RoadmapCanvasView`).
    public static let chartPalette: [UInt32] = [
        0xFF2563EB, // Blue
        0xFF0D9488, // Teal
        0xFFEA580C, // Orange
        0xFF7C3AED, // Violet
        0xFF16A34A, // Green
        0xFFDB2777, // Pink
        0xFF0284C7, // Sky
        0xFFD97706, // Amber
        0xFF4F46E5, // Indigo
        0xFFDC2626, // Red
        0xFF059669, // Emerald
        0xFF9333EA  // Purple
    ]

    /// Avatar colors matching Android `AvatarFormat.java`.
    public static let avatarPalette: [UInt32] = [
        0xFF0F766E, // Teal (DE)
        0xFFB45309, // Warm Brown/Amber (AR)
        0xFF2563EB, // Blue
        0xFF7C3AED, // Purple
        0xFF15803D, // Green
        0xFF0369A1, // Sky
        0xFFBE185D, // Rose
        0xFF4338CA  // Indigo
    ]

    public static func avatarColor(for label: String) -> UInt32 {
        let trimmed = label.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return avatarPalette[0] }
        let upper = trimmed.uppercased()
        if upper == "ARK" || upper.hasPrefix("AGENT:") { return 0xFFB45309 }
        if upper == "DEMO" { return 0xFF0F766E }
        var hash: UInt64 = 5381
        for b in upper.utf8 {
            hash = ((hash << 5) &+ hash) &+ UInt64(b)
        }
        return avatarPalette[Int(hash % UInt64(avatarPalette.count))]
    }

    public static func initials(for name: String) -> String {
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return "AR" }
        let clean = trimmed.replacingOccurrences(of: "agent:", with: "")
            .trimmingCharacters(in: .whitespacesAndNewlines)
        let chars = Array(clean)
        if chars.count >= 2 {
            return String(chars[0...1]).uppercased()
        }
        return String(chars[0]).uppercased()
    }

    // MARK: - WCAG 2.1 contrast math (exact parity with ArkTheme.java)

    public static func relativeLuminance(_ argb: UInt32) -> Double {
        let r = linearize(Double((argb >> 16) & 0xFF) / 255.0)
        let g = linearize(Double((argb >> 8) & 0xFF) / 255.0)
        let b = linearize(Double(argb & 0xFF) / 255.0)
        return 0.2126 * r + 0.7152 * g + 0.0722 * b
    }

    private static func linearize(_ c: Double) -> Double {
        c <= 0.03928 ? c / 12.92 : pow((c + 0.055) / 1.055, 2.4)
    }

    public static func contrastRatio(_ fg: UInt32, _ bg: UInt32) -> Double {
        let l1 = relativeLuminance(fg)
        let l2 = relativeLuminance(bg)
        return (max(l1, l2) + 0.05) / (min(l1, l2) + 0.05)
    }

    public static func blendRgb(_ from: UInt32, _ to: UInt32, t: Double) -> UInt32 {
        let clamped = max(0.0, min(1.0, t))
        let r1 = Double((from >> 16) & 0xFF), g1 = Double((from >> 8) & 0xFF), b1 = Double(from & 0xFF)
        let r2 = Double((to >> 16) & 0xFF), g2 = Double((to >> 8) & 0xFF), b2 = Double(to & 0xFF)
        let r = UInt32((r1 + (r2 - r1) * clamped).rounded()) & 0xFF
        let g = UInt32((g1 + (g2 - g1) * clamped).rounded()) & 0xFF
        let b = UInt32((b1 + (b2 - b1) * clamped).rounded()) & 0xFF
        return 0xFF000000 | (r << 16) | (g << 8) | b
    }

    public static func ensureContrast(
        _ color: UInt32,
        against bg: UInt32,
        minRatio: Double = wcagAA,
        lighten: Bool
    ) -> UInt32 {
        if contrastRatio(color, bg) >= minRatio { return color }
        let target: UInt32 = lighten ? 0xFFFFFFFF : 0xFF000000
        var lo = 0.0
        var hi = 1.0
        var best = target
        for _ in 0..<12 {
            let mid = (lo + hi) * 0.5
            let candidate = blendRgb(color, target, t: mid)
            if contrastRatio(candidate, bg) >= minRatio {
                best = candidate
                hi = mid
            } else {
                lo = mid
            }
        }
        return best
    }

    public static func parseHex(_ raw: String) -> UInt32? {
        let s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard s.hasPrefix("#") else { return nil }
        let body = String(s.dropFirst())
        if body.count == 6, let val = UInt32(body, radix: 16) {
            return 0xFF000000 | val
        }
        if body.count == 8, let val = UInt32(body, radix: 16) {
            return val
        }
        return nil
    }
}
