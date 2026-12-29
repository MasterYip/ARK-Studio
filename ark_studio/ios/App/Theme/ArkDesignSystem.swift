// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
#if canImport(UIKit)
import UIKit
#endif
import ArkCore

// MARK: - SwiftUI Color Bridge

public extension Color {
    init(argb: UInt32) {
        let a = Double((argb >> 24) & 0xFF) / 255.0
        let r = Double((argb >> 16) & 0xFF) / 255.0
        let g = Double((argb >> 8) & 0xFF) / 255.0
        let b = Double(argb & 0xFF) / 255.0
        self.init(.sRGB, red: r, green: g, blue: b, opacity: a)
    }
}

/// SwiftUI view palette mirroring Android `ZhihuReviewCardView.zhihu*` & `design/color-tokens.json`.
public struct ArkPalette: Sendable {
    public let isDark: Bool
    public let surfaces: ArkThemeTokens.SurfaceTokens

    public init(colorScheme: ColorScheme) {
        self.isDark = (colorScheme == .dark)
        self.surfaces = ArkThemeTokens.surfaces(dark: self.isDark)
    }

    public var canvas: Color { Color(argb: surfaces.canvas) }
    public var surface: Color { Color(argb: surfaces.surface) }
    public var chrome: Color { Color(argb: surfaces.chrome) }
    public var hairline: Color { Color(argb: surfaces.hairline) }
    public var nestedReplyBg: Color { Color(argb: surfaces.nestedReplyBg) }
    public var brandBlue: Color { Color(argb: surfaces.brandBlue) }
    public var blue: Color { Color(argb: surfaces.blue) }
    public var blueSoft: Color { Color(argb: surfaces.blueSoft) }
    public var calloutBg: Color { Color(argb: surfaces.calloutBg) }
    public var title: Color { Color(argb: surfaces.title) }
    public var body: Color { Color(argb: surfaces.body) }
    public var muted: Color { Color(argb: surfaces.muted) }
    public var pillBg: Color { Color(argb: surfaces.pillBg) }
    public var border: Color { Color(argb: surfaces.border) }

    public func role(_ r: ArkThemeTokens.SemanticRole) -> ArkThemeTokens.RoleColors {
        ArkThemeTokens.role(r, dark: isDark)
    }

    public func roleBase(_ r: ArkThemeTokens.SemanticRole) -> Color { Color(argb: role(r).base) }
    public func roleSolid(_ r: ArkThemeTokens.SemanticRole) -> Color { Color(argb: role(r).solid) }
    public func roleOn(_ r: ArkThemeTokens.SemanticRole) -> Color { Color(argb: role(r).on) }
    public func roleBg(_ r: ArkThemeTokens.SemanticRole) -> Color { Color(argb: role(r).bg) }
    public func roleBorder(_ r: ArkThemeTokens.SemanticRole) -> Color { Color(argb: role(r).border) }
}

// MARK: - Device-local UI Preferences (matches Android UiModeStore + AppSettingsActivity)

public enum ExperienceMode: String, CaseIterable, Sendable {
    case `default` = "default"
    case advanced = "advanced"
    case web = "web"
}

public enum FeedLayoutMode: String, CaseIterable, Sendable {
    case zhihu = "zhihu"
    case waterfall = "waterfall"
}

public enum AppearanceMode: String, CaseIterable, Sendable {
    case system = "system"
    case light = "light"
    case dark = "dark"

    public var colorScheme: ColorScheme? {
        switch self {
        case .system: return nil
        case .light: return .light
        case .dark: return .dark
        }
    }
}

public enum FontSizePreset: Int, CaseIterable, Sendable {
    case compact = 0
    case small = 1
    case normal = 2
    case large = 3

    public var dynamicTypeSize: DynamicTypeSize {
        switch self {
        case .compact: return .xSmall
        case .small: return .small
        case .normal: return .medium
        case .large: return .large
        }
    }
}

@MainActor
public final class ArkAppPreferences: ObservableObject {
    private enum Keys {
        static let experienceMode = "ark.ui.experience_mode"
        static let feedLayout = "ark.ui.feed_layout"
        static let appearance = "ark.ui.appearance"
        static let fontSize = "ark.ui.font_size"
        static let curvePrefs = "ark.ui.token_curve_prefs"
        static let highContrast = "ark.ui.high_contrast"
        static let softDark = "ark.ui.soft_dark"
    }

    @Published public var experienceMode: ExperienceMode {
        didSet { defaults.set(experienceMode.rawValue, forKey: Keys.experienceMode) }
    }
    @Published public var feedLayout: FeedLayoutMode {
        didSet { defaults.set(feedLayout.rawValue, forKey: Keys.feedLayout) }
    }
    @Published public var appearance: AppearanceMode {
        didSet { defaults.set(appearance.rawValue, forKey: Keys.appearance) }
    }
    @Published public var fontSize: FontSizePreset {
        didSet { defaults.set(fontSize.rawValue, forKey: Keys.fontSize) }
    }
    @Published public var highContrast: Bool {
        didSet { defaults.set(highContrast, forKey: Keys.highContrast) }
    }
    @Published public var softDark: Bool {
        didSet { defaults.set(softDark, forKey: Keys.softDark) }
    }
    @Published public var curvePrefs: TokenCurveScale.CurvePrefs {
        didSet {
            if let data = try? JSONEncoder().encode(curvePrefs) {
                defaults.set(data, forKey: Keys.curvePrefs)
            }
        }
    }

    private let defaults: UserDefaults

    public init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        self.experienceMode = ExperienceMode(rawValue: defaults.string(forKey: Keys.experienceMode) ?? "") ?? .default
        self.feedLayout = FeedLayoutMode(rawValue: defaults.string(forKey: Keys.feedLayout) ?? "") ?? .zhihu
        self.appearance = AppearanceMode(rawValue: defaults.string(forKey: Keys.appearance) ?? "") ?? .system
        let rawFont = defaults.object(forKey: Keys.fontSize) as? Int ?? FontSizePreset.normal.rawValue
        self.fontSize = FontSizePreset(rawValue: rawFont) ?? .normal
        self.highContrast = defaults.object(forKey: Keys.highContrast) as? Bool ?? false
        self.softDark = defaults.object(forKey: Keys.softDark) as? Bool ?? true
        if let data = defaults.data(forKey: Keys.curvePrefs),
           let decoded = try? JSONDecoder().decode(TokenCurveScale.CurvePrefs.self, from: data) {
            self.curvePrefs = decoded
        } else {
            self.curvePrefs = .default
        }
    }

    public func reset() {
        experienceMode = .default
        feedLayout = .zhihu
        appearance = .system
        fontSize = .normal
        highContrast = false
        softDark = true
        curvePrefs = .default
    }
}

// MARK: - ARK Prism Vector Logo (exact paths from Android res/drawable/ic_ark_prism.xml)

public struct ArkPrismLogo: View {
    public var size: CGFloat

    public init(size: CGFloat = 34) {
        self.size = size
    }

    public var body: some View {
        ZStack {
            // Left dark-blue facet: M48,8 L5,86 H42 L48,62 Z
            Path { p in
                let s = size / 100.0
                p.move(to: CGPoint(x: 48 * s, y: 8 * s))
                p.addLine(to: CGPoint(x: 5 * s, y: 86 * s))
                p.addLine(to: CGPoint(x: 42 * s, y: 86 * s))
                p.addLine(to: CGPoint(x: 48 * s, y: 62 * s))
                p.closeSubpath()
            }
            .fill(Color(argb: 0xFF1D4ED8))

            // Right brand-blue facet: M52,8 L95,86 H58 L52,62 Z
            Path { p in
                let s = size / 100.0
                p.move(to: CGPoint(x: 52 * s, y: 8 * s))
                p.addLine(to: CGPoint(x: 95 * s, y: 86 * s))
                p.addLine(to: CGPoint(x: 58 * s, y: 86 * s))
                p.addLine(to: CGPoint(x: 52 * s, y: 62 * s))
                p.closeSubpath()
            }
            .fill(Color(argb: 0xFF2563EB))
        }
        .frame(width: size, height: size)
        .accessibilityLabel("ARK Studio")
    }
}

// MARK: - Shared Android-Aligned UI Components

public struct ArkHairline: View {
    @Environment(\.colorScheme) private var scheme
    public init() {}

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        Rectangle()
            .fill(p.hairline)
            .frame(height: 1.0 / max(1.0, displayScale))
    }

    private var displayScale: CGFloat {
        #if os(iOS)
        return UIScreen.main.scale
        #else
        return 2.0
        #endif
    }
}

public struct ArkPillButton: View {
    public let title: String
    public let systemImage: String?
    public let foreground: Color
    public let background: Color
    public let fontSize: CGFloat
    public let bold: Bool
    public let height: CGFloat
    public let fullWidth: Bool
    public let action: () -> Void

    public init(
        _ title: String,
        systemImage: String? = nil,
        foreground: Color,
        background: Color,
        fontSize: CGFloat = 14.5,
        bold: Bool = true,
        height: CGFloat = 44,
        fullWidth: Bool = true,
        action: @escaping () -> Void
    ) {
        self.title = title
        self.systemImage = systemImage
        self.foreground = foreground
        self.background = background
        self.fontSize = fontSize
        self.bold = bold
        self.height = height
        self.fullWidth = fullWidth
        self.action = action
    }

    public var body: some View {
        Button(action: action) {
            HStack(spacing: 6) {
                if let systemImage {
                    Image(systemName: systemImage)
                        .font(.system(size: fontSize - 0.5, weight: bold ? .semibold : .medium))
                }
                Text(title)
                    .font(.system(size: fontSize, weight: bold ? .semibold : .medium))
                    .lineLimit(1)
            }
            .foregroundStyle(foreground)
            .padding(.horizontal, 14)
            .frame(maxWidth: fullWidth ? .infinity : nil)
            .frame(height: height)
            .background(background)
            .clipShape(Capsule())
        }
        .buttonStyle(.plain)
    }
}

public struct ArkStatusChip: View {
    public let text: String
    public let foreground: Color
    public let background: Color
    public let fontSize: CGFloat

    public init(_ text: String, foreground: Color, background: Color, fontSize: CGFloat = 11.5) {
        self.text = text
        self.foreground = foreground
        self.background = background
        self.fontSize = fontSize
    }

    public var body: some View {
        Text(text)
            .font(.system(size: fontSize, weight: .medium))
            .lineLimit(1)
            .foregroundStyle(foreground)
            .padding(.horizontal, 9)
            .padding(.vertical, 3.5)
            .background(background)
            .clipShape(Capsule())
    }
}

/// Android-exact rounded capsule segmented pill toggle (`默认 | 高级 | Web`, `阅读流 | 瀑布流`).
public struct ArkSegmentPillGroup<Value: Hashable>: View {
    public let options: [(Value, String)]
    @Binding public var selection: Value

    @Environment(\.colorScheme) private var scheme

    public init(options: [(Value, String)], selection: Binding<Value>) {
        self.options = options
        self._selection = selection
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        HStack(spacing: 2) {
            ForEach(Array(options.enumerated()), id: \.offset) { _, opt in
                let active = (selection == opt.0)
                Button {
                    selection = opt.0
                } label: {
                    Text(opt.1)
                        .font(.system(size: 13, weight: active ? .semibold : .regular))
                        .foregroundStyle(active ? Color.white : p.muted)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 6)
                        .background(active ? p.brandBlue : Color.clear)
                        .clipShape(Capsule())
                }
                .buttonStyle(.plain)
            }
        }
        .padding(3)
        .background(p.pillBg)
        .clipShape(Capsule())
    }
}

/// Android Material-style checkbox row with square rounded blue checkmark.
public struct ArkCheckboxRow: View {
    public let title: String
    @Binding public var isOn: Bool

    @Environment(\.colorScheme) private var scheme

    public init(_ title: String, isOn: Binding<Bool>) {
        self.title = title
        self._isOn = isOn
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        Button {
            isOn.toggle()
        } label: {
            HStack(spacing: 12) {
                ZStack {
                    RoundedRectangle(cornerRadius: 4)
                        .fill(isOn ? p.brandBlue : Color.clear)
                        .frame(width: 20, height: 20)
                        .overlay(
                            RoundedRectangle(cornerRadius: 4)
                                .stroke(isOn ? p.brandBlue : p.muted.opacity(0.8), lineWidth: 1.8)
                        )
                    if isOn {
                        Image(systemName: "checkmark")
                            .font(.system(size: 12, weight: .bold))
                            .foregroundStyle(Color.white)
                    }
                }
                Text(title)
                    .font(.system(size: 15))
                    .foregroundStyle(p.title)
                Spacer()
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

public struct ArkUnreadBadge: View {
    public let count: Int
    @Environment(\.colorScheme) private var scheme

    public init(count: Int) {
        self.count = count
    }

    public var body: some View {
        if count > 0 {
            let p = ArkPalette(colorScheme: scheme)
            Text(count > 99 ? "99+" : "\(count)")
                .font(.system(size: 10.5, weight: .bold))
                .foregroundStyle(p.roleOn(.unread))
                .padding(.horizontal, count >= 10 ? 5.5 : 4.5)
                .frame(minWidth: 18, minHeight: 18)
                .background(p.roleSolid(.unread))
                .clipShape(Capsule())
        }
    }
}

public struct ArkAvatarCircle: View {
    public let name: String
    public let size: CGFloat

    public init(name: String, size: CGFloat = 24) {
        self.name = name
        self.size = size
    }

    public var body: some View {
        let bg = Color(argb: ArkThemeTokens.avatarColor(for: name))
        let initials = ArkThemeTokens.initials(for: name)
        Text(initials)
            .font(.system(size: size * 0.42, weight: .bold))
            .foregroundStyle(Color.white)
            .frame(width: size, height: size)
            .background(bg)
            .clipShape(Circle())
    }
}

/// Relative time formatter matching Android Zhihu card timestamps (`刚刚`, `8 分钟前`, `2 小时前`, `3 天前`).
public enum ArkTimeFormat {
    public static func relative(_ iso: String) -> String {
        let trimmed = iso.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return "" }
        let iso1 = ISO8601DateFormatter()
        iso1.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let iso2 = ISO8601DateFormatter()
        iso2.formatOptions = [.withInternetDateTime]
        guard let date = iso1.date(from: trimmed) ?? iso2.date(from: trimmed) else {
            return String(trimmed.prefix(16))
        }
        let sec = max(0, Int(Date().timeIntervalSince(date)))
        let zh = Locale.preferredLanguages.first?.lowercased().hasPrefix("zh") == true
        if sec < 60 { return zh ? "刚刚" : "Just now" }
        let min = sec / 60
        if min < 60 { return zh ? "\(min) 分钟前" : "\(min)m ago" }
        let hr = min / 60
        if hr < 24 { return zh ? "\(hr) 小时前" : "\(hr)h ago" }
        let day = hr / 24
        if day < 30 { return zh ? "\(day) 天前" : "\(day)d ago" }
        let fmt = DateFormatter()
        fmt.dateFormat = "MM-dd"
        return fmt.string(from: date)
    }
}

/// Authenticated remote image loader using Bearer `arkm_...` token (never leaks token to URL query).
public struct ArkAuthenticatedImage: View {
    public let relativeOrAbsoluteUrl: String
    public let baseUrl: String
    public let token: String
    public let deviceId: String
    public let contentMode: ContentMode

    @State private var imageData: Data?
    @State private var failed = false

    public init(
        url: String,
        baseUrl: String,
        token: String,
        deviceId: String,
        contentMode: ContentMode = .fill
    ) {
        self.relativeOrAbsoluteUrl = url
        self.baseUrl = baseUrl
        self.token = token
        self.deviceId = deviceId
        self.contentMode = contentMode
    }

    public var body: some View {
        Group {
            #if os(iOS)
            if let data = imageData, let ui = UIImage(data: data) {
                Image(uiImage: ui)
                    .resizable()
                    .aspectRatio(contentMode: contentMode)
            } else if failed {
                ZStack {
                    Color.gray.opacity(0.14)
                    Image(systemName: "photo")
                        .foregroundStyle(.secondary)
                }
            } else {
                ZStack {
                    Color.gray.opacity(0.1)
                    ProgressView().controlSize(.small)
                }
            }
            #else
            Color.gray.opacity(0.12)
            #endif
        }
        .task(id: relativeOrAbsoluteUrl) {
            await load()
        }
    }

    private func load() async {
        guard imageData == nil else { return }
        let client = ArkApiClient(baseUrl: baseUrl, token: token, deviceId: deviceId)
        do {
            let data = try await client.fetchData(pathOrUrl: relativeOrAbsoluteUrl)
            await MainActor.run {
                self.imageData = data
            }
        } catch {
            await MainActor.run {
                self.failed = true
            }
        }
    }
}

/// Clean native Markdown block renderer (headings, bullet/numbered lists, callouts, fenced code, tables, prose).
public struct ArkMarkdownView: View {
    public let markdown: String
    @Environment(\.colorScheme) private var scheme

    public init(_ markdown: String) {
        self.markdown = markdown
    }

    private enum Block: Identifiable {
        case heading(Int, String)
        case paragraph(String)
        case bullet(String)
        case code(String)
        case quote(String)
        case table([[String]])

        var id: String {
            switch self {
            case .heading(let l, let t): return "h\(l):\(t.prefix(40))"
            case .paragraph(let t): return "p:\(t.prefix(40)):\(t.count)"
            case .bullet(let t): return "b:\(t.prefix(40)):\(t.count)"
            case .code(let t): return "c:\(t.prefix(40)):\(t.count)"
            case .quote(let t): return "q:\(t.prefix(40)):\(t.count)"
            case .table(let r): return "t:\(r.count):\(r.first?.first ?? "")"
            }
        }
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        let blocks = parseBlocks(markdown)
        VStack(alignment: .leading, spacing: 10) {
            ForEach(Array(blocks.enumerated()), id: \.offset) { _, block in
                switch block {
                case .heading(let level, let text):
                    VStack(alignment: .leading, spacing: 4) {
                        Text(inlineAttributed(text))
                            .font(.system(size: level == 1 ? 19 : (level == 2 ? 16.5 : 15), weight: .bold))
                            .foregroundStyle(p.title)
                        if level <= 2 {
                            ArkHairline()
                        }
                    }
                    .padding(.top, 4)

                case .paragraph(let text):
                    Text(inlineAttributed(text))
                        .font(.system(size: 15))
                        .foregroundStyle(p.body)
                        .lineSpacing(4)
                        .fixedSize(horizontal: false, vertical: true)

                case .bullet(let text):
                    HStack(alignment: .top, spacing: 8) {
                        Text("•")
                            .font(.system(size: 15, weight: .bold))
                            .foregroundStyle(p.blue)
                        Text(inlineAttributed(text))
                            .font(.system(size: 14.5))
                            .foregroundStyle(p.body)
                            .lineSpacing(3)
                            .fixedSize(horizontal: false, vertical: true)
                    }

                case .quote(let text):
                    HStack(spacing: 0) {
                        Rectangle()
                            .fill(p.blue)
                            .frame(width: 3)
                        Text(inlineAttributed(text))
                            .font(.system(size: 14))
                            .foregroundStyle(p.body)
                            .padding(.horizontal, 10)
                            .padding(.vertical, 8)
                    }
                    .background(p.calloutBg)
                    .clipShape(RoundedRectangle(cornerRadius: 8))

                case .code(let code):
                    ScrollView(.horizontal, showsIndicators: false) {
                        Text(code)
                            .font(.system(size: 12.5, design: .monospaced))
                            .foregroundStyle(p.title)
                            .padding(10)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(p.nestedReplyBg)
                    .clipShape(RoundedRectangle(cornerRadius: 8))
                    .overlay(RoundedRectangle(cornerRadius: 8).stroke(p.border, lineWidth: 0.75))

                case .table(let rows):
                    ScrollView(.horizontal, showsIndicators: false) {
                        VStack(alignment: .leading, spacing: 0) {
                            ForEach(Array(rows.enumerated()), id: \.offset) { rIdx, cols in
                                HStack(spacing: 0) {
                                    ForEach(Array(cols.enumerated()), id: \.offset) { _, cell in
                                        Text(inlineAttributed(cell))
                                            .font(.system(size: 12.5, weight: rIdx == 0 ? .semibold : .regular))
                                            .foregroundStyle(rIdx == 0 ? p.title : p.body)
                                            .padding(.horizontal, 8)
                                            .padding(.vertical, 6)
                                            .frame(minWidth: 96, alignment: .leading)
                                    }
                                }
                                .background(rIdx == 0 ? p.pillBg : (rIdx % 2 == 1 ? p.surface : p.nestedReplyBg))
                                ArkHairline()
                            }
                        }
                        .clipShape(RoundedRectangle(cornerRadius: 8))
                        .overlay(RoundedRectangle(cornerRadius: 8).stroke(p.border, lineWidth: 0.75))
                    }
                }
            }
        }
    }

    private func inlineAttributed(_ raw: String) -> AttributedString {
        let stripped = raw.replacingOccurrences(of: #"\s*\{#[a-zA-Z0-9_-]+\}\s*$"#, with: "", options: .regularExpression)
        if let attr = try? AttributedString(markdown: stripped, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace)) {
            return attr
        }
        return AttributedString(stripped)
    }

    private func parseBlocks(_ raw: String) -> [Block] {
        var result: [Block] = []
        let lines = raw.components(separatedBy: .newlines)
        var i = 0
        while i < lines.count {
            let line = lines[i]
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if trimmed.isEmpty || trimmed == "---" || trimmed == "***" {
                i += 1
                continue
            }
            if trimmed.hasPrefix("```") {
                var codeLines: [String] = []
                i += 1
                while i < lines.count && !lines[i].trimmingCharacters(in: .whitespaces).hasPrefix("```") {
                    codeLines.append(lines[i])
                    i += 1
                }
                i += 1
                result.append(.code(codeLines.joined(separator: "\n")))
                continue
            }
            if trimmed.hasPrefix("### ") {
                result.append(.heading(3, String(trimmed.dropFirst(4))))
                i += 1
                continue
            }
            if trimmed.hasPrefix("## ") {
                result.append(.heading(2, String(trimmed.dropFirst(3))))
                i += 1
                continue
            }
            if trimmed.hasPrefix("# ") {
                result.append(.heading(1, String(trimmed.dropFirst(2))))
                i += 1
                continue
            }
            if trimmed.hasPrefix("> ") {
                var qLines: [String] = []
                while i < lines.count && lines[i].trimmingCharacters(in: .whitespaces).hasPrefix(">") {
                    let t = lines[i].trimmingCharacters(in: .whitespaces)
                    qLines.append(t.hasPrefix("> ") ? String(t.dropFirst(2)) : String(t.dropFirst(1)))
                    i += 1
                }
                result.append(.quote(qLines.joined(separator: "\n")))
                continue
            }
            if trimmed.hasPrefix("|") && trimmed.hasSuffix("|") {
                var rows: [[String]] = []
                while i < lines.count {
                    let t = lines[i].trimmingCharacters(in: .whitespaces)
                    guard t.hasPrefix("|") && t.hasSuffix("|") else { break }
                    let cells = t.dropFirst().dropLast().split(separator: "|", omittingEmptySubsequences: false)
                        .map { $0.trimmingCharacters(in: .whitespaces) }
                    let isSeparator = cells.allSatisfy { cell in
                        let c = cell.replacingOccurrences(of: "-", with: "").replacingOccurrences(of: ":", with: "")
                        return c.isEmpty
                    }
                    if !isSeparator { rows.append(cells) }
                    i += 1
                }
                if !rows.isEmpty { result.append(.table(rows)) }
                continue
            }
            if trimmed.hasPrefix("- ") || trimmed.hasPrefix("* ") {
                result.append(.bullet(String(trimmed.dropFirst(2))))
                i += 1
                continue
            }
            if let r = trimmed.range(of: #"^\d+\.\s+"#, options: .regularExpression) {
                result.append(.bullet(String(trimmed[r.upperBound...])))
                i += 1
                continue
            }
            // Skip pure image lines (shown in gallery)
            if trimmed.hasPrefix("![") && trimmed.contains("](") && trimmed.hasSuffix(")") {
                i += 1
                continue
            }
            var para: [String] = [trimmed]
            i += 1
            while i < lines.count {
                let next = lines[i].trimmingCharacters(in: .whitespaces)
                if next.isEmpty || next.hasPrefix("#") || next.hasPrefix("```") || next.hasPrefix("- ")
                    || next.hasPrefix("* ") || next.hasPrefix("> ") || next.hasPrefix("|") {
                    break
                }
                para.append(next)
                i += 1
            }
            result.append(.paragraph(para.joined(separator: " ")))
        }
        return result
    }
}
