// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
import ArkCore

/// SwiftUI port of Android `NodeSeaBackdropView.java`:
/// 82-node deterministic 3D perspective constellation with central clearing around the ARK Prism mark,
/// soft glow halos, subtle nearest-neighbor filaments, and smooth tap-to-skip fade-out.
public struct NodeSeaSplashView: View {
    public let onDismiss: () -> Void

    @Environment(\.colorScheme) private var scheme
    @State private var opacity: Double = 1.0
    @State private var dismissed = false

    private struct Node3D {
        let x: Double
        let y: Double
        let z: Double
        let radius: Double
        let colorIndex: Int
        let phase: Double
        let speed: Double
        let amp: Double
    }

    private struct Edge3D {
        let a: Int
        let b: Int
        let factor: Double
    }

    private static let constellation: ([Node3D], [Edge3D]) = {
        var state: UInt64 = 0xA8C57D10
        func nextRand() -> Double {
            state = state &* 6364136223846793005 &+ 1442695040888963407
            return Double((state >> 33) & 0x7FFFFFFF) / Double(0x7FFFFFFF)
        }
        var nodes: [Node3D] = []
        for i in 0..<82 {
            let theta = nextRand() * Double.pi * 2.0
            let phi = acos(2.0 * nextRand() - 1.0)
            let r = 0.55 + nextRand() * 0.65
            let x = r * sin(phi) * cos(theta)
            let y = r * sin(phi) * sin(theta) * 1.25
            let z = r * cos(phi)
            nodes.append(Node3D(
                x: x, y: y, z: z,
                radius: 1.8 + nextRand() * 2.4,
                colorIndex: i % 3,
                phase: nextRand() * Double.pi * 2.0,
                speed: 0.4 + nextRand() * 0.6,
                amp: 0.02 + nextRand() * 0.03
            ))
        }
        var edges: [Edge3D] = []
        for i in 0..<nodes.count {
            for j in (i + 1)..<nodes.count {
                let dx = nodes[i].x - nodes[j].x
                let dy = nodes[i].y - nodes[j].y
                let dz = nodes[i].z - nodes[j].z
                let dist = sqrt(dx * dx + dy * dy + dz * dz)
                if dist < 0.56 {
                    edges.append(Edge3D(a: i, b: j, factor: max(0, 1.0 - dist / 0.56)))
                    if edges.count >= 132 { break }
                }
            }
            if edges.count >= 132 { break }
        }
        return (nodes, edges)
    }()

    public init(onDismiss: @escaping () -> Void) {
        self.onDismiss = onDismiss
    }

    public var body: some View {
        let isDark = (scheme == .dark)
        let centerBg = isDark ? Color(argb: 0xFF101829) : Color(argb: 0xFFFAFBFD)
        let edgeBg = isDark ? Color(argb: 0xFF0B101B) : Color(argb: 0xFFF0F5FC)
        let palette: [Color] = isDark
            ? [Color(argb: 0xFF3B82F6), Color(argb: 0xFF38BDF8), Color(argb: 0xFF818CF8)]
            : [Color(argb: 0xFF2563EB), Color(argb: 0xFF0284C7), Color(argb: 0xFF4F46E5)]
        let p = ArkPalette(colorScheme: scheme)

        ZStack {
            RadialGradient(
                gradient: Gradient(colors: [centerBg, edgeBg]),
                center: .center,
                startRadius: 20,
                endRadius: 480
            )
            .ignoresSafeArea()

            TimelineView(.animation(minimumInterval: 1.0 / 30.0)) { timeline in
                let t = timeline.date.timeIntervalSinceReferenceDate
                Canvas { ctx, size in
                    let cx = size.width * 0.5
                    let cy = size.height * 0.5
                    let scale = min(size.width, size.height) * 0.52
                    let rot = t * 0.14
                    let cosR = cos(rot)
                    let sinR = sin(rot)

                    let (nodes, edges) = Self.constellation
                    var pts = [(CGPoint, Double, Double)](repeating: (.zero, 0, 0), count: nodes.count)

                    for (idx, n) in nodes.enumerated() {
                        let dy = sin(t * n.speed + n.phase) * n.amp
                        let rx = n.x * cosR - n.z * sinR
                        let rz = n.x * sinR + n.z * cosR
                        let denom = max(0.35, 1.55 - rz * 0.55)
                        let px = cx + (rx * 1.35 / denom) * scale
                        let py = cy + ((n.y + dy) * 1.35 / denom) * scale
                        let distCenter = hypot((px - cx) / max(1, size.width * 0.34), (py - cy) / max(1, size.height * 0.22))
                        let clearMask = min(1.0, max(0.0, (distCenter - 0.55) / 0.55))
                        let depthAlpha = min(1.0, max(0.18, (rz + 1.2) / 2.4))
                        pts[idx] = (CGPoint(x: px, y: py), n.radius * (1.2 / denom), clearMask * depthAlpha)
                    }

                    for e in edges {
                        let p1 = pts[e.a]
                        let p2 = pts[e.b]
                        let alpha = min(p1.2, p2.2) * e.factor * (isDark ? 0.22 : 0.14)
                        if alpha > 0.015 {
                            var path = Path()
                            path.move(to: p1.0)
                            path.addLine(to: p2.0)
                            ctx.stroke(path, with: .color(palette[0].opacity(alpha)), lineWidth: 0.9)
                        }
                    }

                    for (idx, n) in nodes.enumerated() {
                        let (pt, rad, alpha) = pts[idx]
                        if alpha <= 0.02 { continue }
                        let col = palette[n.colorIndex]
                        let haloRect = CGRect(x: pt.x - rad * 2.4, y: pt.y - rad * 2.4, width: rad * 4.8, height: rad * 4.8)
                        ctx.fill(Path(ellipseIn: haloRect), with: .color(col.opacity(alpha * (isDark ? 0.20 : 0.12))))
                        let coreRect = CGRect(x: pt.x - rad, y: pt.y - rad, width: rad * 2, height: rad * 2)
                        ctx.fill(Path(ellipseIn: coreRect), with: .color(col.opacity(alpha * (isDark ? 0.72 : 0.52))))
                    }
                }
            }
            .ignoresSafeArea()

            VStack(spacing: 14) {
                ArkPrismLogo(size: 62)
                Text("ARK Studio")
                    .font(.system(size: 24, weight: .bold))
                    .foregroundStyle(p.title)
                Text(NSLocalizedString("servers_subtitle", comment: ""))
                    .font(.system(size: 13))
                    .foregroundStyle(p.muted)
            }
        }
        .opacity(opacity)
        .contentShape(Rectangle())
        .onTapGesture {
            triggerDismiss()
        }
        .task {
            try? await Task.sleep(nanoseconds: 750_000_000)
            triggerDismiss()
        }
    }

    private func triggerDismiss() {
        guard !dismissed else { return }
        dismissed = true
        withAnimation(.easeOut(duration: 0.22)) {
            opacity = 0.0
        }
        Task {
            try? await Task.sleep(nanoseconds: 240_000_000)
            onDismiss()
        }
    }
}
