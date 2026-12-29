// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
import WebKit
import zlib
import ArkCore

/// Native Map Tab aligned 1:1 with Android `SimpleMapPage.java` + `RoadmapPanel.java` +
/// `RoadmapTrackCanvas.java` + `RoadmapStalledUi.java` + `RoadmapZoomBar.java`:
/// - Top bar: `☰` Menu, `完整地图 ▾` scope pill, `路线图 ▾` mode pill, `⋯` actions menu.
/// - Segmented mode bar: `路线图` | `图谱` | `时间线` (full-width elevated active pill).
/// - Roadmap Mode: Compact expandable Goal strip + `说明` legend button, horizontal Lane filter
///   chips with stalled badges, pure Portrait vertical tinted lane column Canvas with left date
///   axis, Web/Android node markers (`start`/`ok`/`fail`/`turn`/`merge`), causal Bézier edges,
///   `现在` dashed horizon, active solid/branch arrows & red dashed stalled pause bars (`||`),
///   floating bottom-right vertical `+`/`−`/`Fit` zoom bar, and inline bottom point detail drawer.
/// - Graph Mode: Full-bleed `ForceGraphWebView` reusing Android's exact `App/Resources/force/*`
///   assets via a custom `WKURLSchemeHandler` + `MessageChannel` bridge.
/// - Timeline Mode: Chronological milestone & update stream.
public struct MapTabView: View {
    public enum Mode: String, CaseIterable, Identifiable {
        case roadmap
        case graph
        case timeline

        public var id: String { rawValue }
    }

    @ObservedObject var store: WorkspaceStore
    @ObservedObject var prefs: ArkAppPreferences
    public let onOpenMenu: () -> Void
    public let onOpenWeb: () -> Void

    @Environment(\.colorScheme) private var scheme

    @State private var mode: Mode
    @State private var graphLayout: String = "force"
    @State private var graphSnapshotJSON: String?
    @State private var isLoadingGraph = false
    @State private var selectedPoint: RoadmapDocument.Point?
    @State private var detailUidTarget: String?

    public init(
        store: WorkspaceStore,
        prefs: ArkAppPreferences,
        initialMode: Mode = .roadmap,
        onOpenMenu: @escaping () -> Void,
        onOpenWeb: @escaping () -> Void
    ) {
        self.store = store
        self.prefs = prefs
        self._mode = State(initialValue: initialMode)
        self.onOpenMenu = onOpenMenu
        self.onOpenWeb = onOpenWeb
    }

    private var scopeTitle: String {
        if !store.roadmapScope.isEmpty {
            return "#\(store.roadmapScope)"
        }
        return NSLocalizedString("simple_map_full_map", comment: "")
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        VStack(spacing: 0) {
            // 1. Ultra-minimal top bar matching Android SimpleMapPage:
            //    [☰] [完整地图 ▾]      [路线图 ▾] [⋯]
            HStack(spacing: 8) {
                Button(action: onOpenMenu) {
                    Image(systemName: "line.3.horizontal")
                        .font(.system(size: 18, weight: .semibold))
                        .foregroundStyle(p.title)
                        .frame(width: 34, height: 34)
                }
                .buttonStyle(.plain)

                Menu {
                    Button(NSLocalizedString("simple_map_full_map", comment: "")) {
                        Task { await store.refreshMap(scope: "") }
                    }
                    ForEach(store.branches, id: \.self) { b in
                        Button("#\(b)") {
                            Task { await store.refreshMap(scope: b) }
                        }
                    }
                } label: {
                    HStack(spacing: 4) {
                        Text(scopeTitle)
                            .font(.system(size: 13, weight: .medium))
                            .foregroundStyle(p.title)
                            .lineLimit(1)
                        Image(systemName: "arrowtriangle.down.fill")
                            .font(.system(size: 7))
                            .foregroundStyle(p.muted)
                    }
                    .padding(.horizontal, 11)
                    .padding(.vertical, 6)
                    .background(p.pillBg)
                    .clipShape(Capsule())
                }

                Spacer(minLength: 6)

                Menu {
                    ForEach(Mode.allCases) { m in
                        Button(modeTitle(m)) {
                            selectMode(m)
                        }
                    }
                } label: {
                    HStack(spacing: 4) {
                        Text(modeTitle(mode))
                            .font(.system(size: 12.5, weight: .medium))
                            .foregroundStyle(p.title)
                            .lineLimit(1)
                        Image(systemName: "arrowtriangle.down.fill")
                            .font(.system(size: 7))
                            .foregroundStyle(p.muted)
                    }
                    .padding(.horizontal, 11)
                    .padding(.vertical, 6)
                    .background(p.pillBg)
                    .clipShape(Capsule())
                }

                Menu {
                    Button(NSLocalizedString("action_refresh", comment: "")) {
                        Task {
                            await store.refreshMap()
                            if mode == .graph {
                                await loadGraphSnapshot()
                            }
                        }
                    }
                    Button(NSLocalizedString("open_in_web", comment: ""), action: onOpenWeb)
                } label: {
                    Image(systemName: "ellipsis")
                        .font(.system(size: 16, weight: .semibold))
                        .foregroundStyle(p.muted)
                        .frame(width: 32, height: 32)
                }
            }
            .padding(.horizontal, 10)
            .padding(.top, 6)
            .padding(.bottom, 6)
            .background(p.chrome)

            // 2. Full-width 3-segment mode switcher matching Android RoadmapPanel.ViewBar
            HStack(spacing: 3) {
                ForEach(Mode.allCases) { m in
                    let active = (mode == m)
                    Button {
                        selectMode(m)
                    } label: {
                        Text(modeTitle(m))
                            .font(.system(size: 13.5, weight: active ? .bold : .medium))
                            .foregroundStyle(active ? p.title : p.muted)
                            .frame(maxWidth: .infinity)
                            .padding(.vertical, 7)
                            .background(
                                Group {
                                    if active {
                                        RoundedRectangle(cornerRadius: 8)
                                            .fill(p.surface)
                                            .shadow(color: .black.opacity(scheme == .dark ? 0.25 : 0.08), radius: 2, y: 1)
                                    } else {
                                        Color.clear
                                    }
                                }
                            )
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(3)
            .background(p.pillBg)
            .clipShape(RoundedRectangle(cornerRadius: 10))
            .padding(.horizontal, 10)
            .padding(.bottom, 8)
            .background(p.chrome)

            ArkHairline()

            // 3. Main Stage
            Group {
                switch mode {
                case .roadmap:
                    RoadmapCanvasView(
                        roadmap: store.roadmap,
                        isLoading: store.isLoadingMap,
                        selectedPoint: $selectedPoint,
                        onOpenUnit: { uid in detailUidTarget = uid },
                        onRefresh: { Task { await store.refreshMap() } }
                    )
                case .graph:
                    graphStageView(palette: p)
                case .timeline:
                    timelineStageView(palette: p)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .background(p.canvas)
        .task {
            if store.roadmap.lanes.isEmpty {
                await store.refreshMap()
            }
            if mode == .graph && graphSnapshotJSON == nil {
                await loadGraphSnapshot()
            }
        }
        .onChange(of: mode) { newMode in
            if newMode == .graph && graphSnapshotJSON == nil {
                Task { await loadGraphSnapshot() }
            }
        }
        .fullScreenCover(isPresented: Binding(
            get: { detailUidTarget != nil },
            set: { if !$0 { detailUidTarget = nil } }
        )) {
            if let uid = detailUidTarget {
                NavigationStack {
                    UnitDetailView(
                        store: store,
                        prefs: prefs,
                        uid: uid,
                        projectId: store.effectiveProjectId,
                        onOpenWeb: onOpenWeb
                    )
                }
            }
        }
    }

    private func selectMode(_ m: Mode) {
        mode = m
        if m == .graph && graphSnapshotJSON == nil {
            Task { await loadGraphSnapshot() }
        }
    }

    private func modeTitle(_ m: Mode) -> String {
        switch m {
        case .roadmap: return NSLocalizedString("simple_map_mode_roadmap", comment: "")
        case .graph: return NSLocalizedString("simple_map_mode_graph", comment: "")
        case .timeline: return NSLocalizedString("roadmap_view_timeline", comment: "")
        }
    }

    // MARK: - Graph Mode (reusing Android App/Resources/force/*)

    private func graphStageView(palette p: ArkPalette) -> some View {
        ZStack(alignment: .bottomLeading) {
            ForceGraphWebView(
                snapshotJSON: graphSnapshotJSON,
                layoutMode: graphLayout,
                isDark: scheme == .dark,
                projectId: store.effectiveProjectId,
                userName: store.displayUserName,
                readOnly: store.session.isReadOnly,
                onOpenUnit: { uid in
                    detailUidTarget = uid
                }
            )

            // Compact layout pill bar matching Android SimpleMapPage / ForceSurface webLayout keys
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    ForEach([
                        ("force", NSLocalizedString("graph_layout_force", comment: "")),
                        ("mind", NSLocalizedString("graph_layout_layered", comment: "")),
                        ("node", NSLocalizedString("graph_layout_radial", comment: "")),
                        ("timeline", NSLocalizedString("graph_layout_focus", comment: "")),
                    ], id: \.0) { id, label in
                        let active = (graphLayout == id)
                        Button {
                            graphLayout = id
                        } label: {
                            Text(label)
                                .font(.system(size: 12, weight: active ? .semibold : .medium))
                                .foregroundStyle(active ? .white : p.title)
                                .padding(.horizontal, 11)
                                .padding(.vertical, 6)
                                .background(active ? p.brandBlue : p.chrome.opacity(0.92))
                                .clipShape(Capsule())
                                .shadow(color: .black.opacity(0.1), radius: 3, y: 1)
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal, 12)
                .padding(.bottom, 12)
            }

            if isLoadingGraph && graphSnapshotJSON == nil {
                ProgressView()
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
    }

    // MARK: - Timeline Mode

    private func timelineStageView(palette p: ArkPalette) -> some View {
        let sortedPoints = store.roadmap.points.sorted { $0.date > $1.date }
        let laneNames = Dictionary(uniqueKeysWithValues: store.roadmap.lanes.map { ($0.id, $0.name) })
        return ScrollView {
            LazyVStack(alignment: .leading, spacing: 10) {
                if sortedPoints.isEmpty {
                    VStack(spacing: 8) {
                        Image(systemName: "calendar.day.timeline.left")
                            .font(.system(size: 28))
                            .foregroundStyle(p.muted)
                        Text(NSLocalizedString("simple_map_empty", comment: ""))
                            .font(.system(size: 14))
                            .foregroundStyle(p.muted)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 48)
                } else {
                    ForEach(sortedPoints) { pt in
                        Button {
                            if let uid = pt.unitUids.first {
                                detailUidTarget = uid
                            }
                        } label: {
                            HStack(alignment: .top, spacing: 12) {
                                VStack(spacing: 4) {
                                    Circle()
                                        .fill(pt.stalled ? p.roleBase(.error) : p.brandBlue)
                                        .frame(width: 10, height: 10)
                                    Rectangle()
                                        .fill(p.hairline)
                                        .frame(width: 2)
                                        .frame(minHeight: 36)
                                }
                                .padding(.top, 4)

                                VStack(alignment: .leading, spacing: 4) {
                                    HStack(spacing: 6) {
                                        if !pt.date.isEmpty {
                                            Text(pt.date)
                                                .font(.system(size: 11.5, weight: .semibold))
                                                .foregroundStyle(p.muted)
                                        }
                                        let lName = laneNames[pt.lane] ?? pt.lane
                                        if !lName.isEmpty {
                                            ArkStatusChip(lName, foreground: p.blue, background: p.blueSoft, fontSize: 10.5)
                                        }
                                        ArkStatusChip(
                                            RoadmapCanvasView.localizedKind(pt.displayKind),
                                            foreground: p.muted,
                                            background: p.pillBg,
                                            fontSize: 10.5
                                        )
                                    }
                                    Text(pt.label)
                                        .font(.system(size: 14.5, weight: .semibold))
                                        .foregroundStyle(p.title)
                                    if !pt.note.isEmpty {
                                        Text(pt.note)
                                            .font(.system(size: 13))
                                            .foregroundStyle(p.body)
                                            .lineLimit(3)
                                    }
                                }
                                Spacer()
                            }
                            .padding(12)
                            .background(p.surface)
                            .clipShape(RoundedRectangle(cornerRadius: 12))
                            .overlay(RoundedRectangle(cornerRadius: 12).stroke(p.hairline, lineWidth: 1))
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
            .padding(12)
        }
    }

    private func loadGraphSnapshot() async {
        isLoadingGraph = true
        defer { isLoadingGraph = false }
        if let data = try? await store.client.getGraphSnapshotData(projectId: store.effectiveProjectId),
           let str = String(data: data, encoding: .utf8) {
            graphSnapshotJSON = str
        }
    }
}

// MARK: - Native Portrait Vertical Track Roadmap (1:1 port of RoadmapPanel + RoadmapTrackCanvas + RoadmapStalledUi)

public struct RoadmapCanvasView: View {
    public let roadmap: RoadmapDocument
    public let isLoading: Bool
    @Binding public var selectedPoint: RoadmapDocument.Point?
    public let onOpenUnit: (String) -> Void
    public let onRefresh: () -> Void

    @Environment(\.colorScheme) private var scheme
    @State private var selectedLaneId: String = ""
    @State private var goalExpanded: Bool = false
    @State private var showLegendSheet: Bool = false
    @State private var zoomScale: CGFloat = 1.0

    private static let lightLanePalette: [UInt32] = [
        0xFF2563EB, 0xFF0F766E, 0xFF7C3AED, 0xFFB45309, 0xFF0369A1, 0xFF15803D, 0xFFBE185D
    ]
    private static let darkLanePalette: [UInt32] = [
        0xFF60A5FA, 0xFF2DD4BF, 0xFFA78BFA, 0xFFFBBF24, 0xFF38BDF8, 0xFF34D399, 0xFFF472B6
    ]

    public static func laneColor(_ index: Int, dark: Bool) -> Color {
        let arr = dark ? darkLanePalette : lightLanePalette
        return Color(argb: arr[abs(index) % arr.count])
    }

    public static func localizedKind(_ kind: String) -> String {
        switch kind.lowercased() {
        case "start": return NSLocalizedString("roadmap_kind_start", comment: "")
        case "fail": return NSLocalizedString("roadmap_kind_fail", comment: "")
        case "turn": return NSLocalizedString("roadmap_kind_turn", comment: "")
        case "merge": return NSLocalizedString("roadmap_kind_merge", comment: "")
        default: return NSLocalizedString("roadmap_kind_ok", comment: "")
        }
    }

    public var body: some View {
        let p = ArkPalette(colorScheme: scheme)
        let dark = (scheme == .dark)
        let layout = RoadmapPortraitLayout.build(doc: roadmap, selectedLaneId: selectedLaneId)

        VStack(spacing: 0) {
            if isLoading && roadmap.lanes.isEmpty {
                VStack(spacing: 10) {
                    ProgressView()
                    Text(NSLocalizedString("loading", comment: ""))
                        .font(.system(size: 13.5))
                        .foregroundStyle(p.muted)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if roadmap.lanes.isEmpty {
                VStack(spacing: 10) {
                    Image(systemName: "map")
                        .font(.system(size: 30))
                        .foregroundStyle(p.muted)
                    Text(NSLocalizedString("simple_map_empty", comment: ""))
                        .font(.system(size: 14.5, weight: .semibold))
                        .foregroundStyle(p.title)
                    ArkPillButton(
                        NSLocalizedString("action_refresh", comment: ""),
                        foreground: .white,
                        background: p.brandBlue,
                        height: 36,
                        fullWidth: false,
                        action: onRefresh
                    )
                }
                .padding(24)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                // 1. Compact single-row expandable Goal card + blue "说明 / Info" pill
                if !roadmap.goal.isEmpty {
                    goalBannerBar(palette: p)
                        .padding(.horizontal, 10)
                        .padding(.top, 7)
                        .padding(.bottom, roadmap.lanes.count > 1 ? 6 : 4)
                }

                // 2. Horizontal Lane Filter Chips ("全部路线 (N)" + per-lane dot + stalled badge)
                if roadmap.lanes.count > 1 {
                    laneFilterStrip(palette: p, dark: dark)
                        .padding(.bottom, 6)
                }

                // 3. Portrait Vertical Tinted Track Canvas + Floating Vertical Zoom Bar
                ZStack(alignment: .bottomTrailing) {
                    GeometryReader { geo in
                        let geom = RoadmapCanvasGeometry.build(
                            layout: layout,
                            viewportWidth: max(320, geo.size.width),
                            zoomScale: zoomScale
                        )
                        ScrollView([.horizontal, .vertical], showsIndicators: true) {
                            Canvas { ctx, size in
                                drawPortraitTrackCanvas(
                                    ctx: &ctx,
                                    size: size,
                                    layout: layout,
                                    geom: geom,
                                    selectedId: selectedPoint?.id ?? "",
                                    palette: p,
                                    dark: dark
                                )
                            }
                            .frame(width: geom.contentWidth, height: max(geom.totalHeight, geo.size.height))
                            .contentShape(Rectangle())
                            .onTapGesture { location in
                                if let hit = geom.hitTest(location) {
                                    if selectedPoint?.id == hit.id {
                                        selectedPoint = nil
                                    } else {
                                        selectedPoint = hit
                                    }
                                } else {
                                    selectedPoint = nil
                                }
                            }
                        }
                        .background(p.canvas)
                    }

                    // Bottom-right vertical zoom control stack (`+` / `−` / Fit) matching RoadmapZoomBar.java
                    verticalZoomBar(palette: p)
                        .padding(.trailing, 12)
                        .padding(.bottom, 12)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)

                // 4. Inline Bottom Point Detail Drawer (exact match to Android RoadmapPanel detail card)
                if let pt = selectedPoint {
                    ArkHairline()
                    pointDetailDrawer(pt, palette: p, dark: dark)
                }
            }
        }
        .sheet(isPresented: $showLegendSheet) {
            roadmapLegendSheet(palette: p, dark: dark)
        }
    }

    // MARK: - Goal Strip & Lane Filter Chips

    private func goalBannerBar(palette p: ArkPalette) -> some View {
        HStack(alignment: goalExpanded ? .top : .center, spacing: 6) {
            Button {
                withAnimation(.easeInOut(duration: 0.18)) {
                    goalExpanded.toggle()
                }
            } label: {
                HStack(alignment: goalExpanded ? .top : .center, spacing: 6) {
                    Text("\(NSLocalizedString("map_goal_heading", comment: "")):")
                        .font(.system(size: 13.5, weight: .bold))
                        .foregroundStyle(p.blue)
                        .fixedSize(horizontal: true, vertical: false)

                    Text(roadmap.goal)
                        .font(.system(size: 13.5, weight: .medium))
                        .foregroundStyle(p.title)
                        .lineLimit(goalExpanded ? nil : 1)
                        .truncationMode(.tail)
                        .multilineTextAlignment(.leading)

                    Spacer(minLength: 4)

                    Image(systemName: goalExpanded ? "arrowtriangle.up.fill" : "arrowtriangle.down.fill")
                        .font(.system(size: 7))
                        .foregroundStyle(p.muted)
                        .padding(.top, goalExpanded ? 5 : 0)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            Button {
                showLegendSheet = true
            } label: {
                Text(NSLocalizedString("roadmap_info", comment: ""))
                    .font(.system(size: 12.5, weight: .semibold))
                    .foregroundStyle(p.blue)
                    .padding(.horizontal, 10)
                    .padding(.vertical, 4)
                    .background(p.blueSoft)
                    .clipShape(Capsule())
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .background(p.surface)
        .clipShape(RoundedRectangle(cornerRadius: 12))
        .overlay(RoundedRectangle(cornerRadius: 12).stroke(p.hairline, lineWidth: 1))
    }

    private func laneFilterStrip(palette p: ArkPalette, dark: Bool) -> some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 7) {
                let allSelected = selectedLaneId.isEmpty
                Button {
                    selectedLaneId = ""
                } label: {
                    Text(String(format: NSLocalizedString("roadmap_all_lanes", comment: ""), roadmap.lanes.count))
                        .font(.system(size: 12.5, weight: allSelected ? .semibold : .medium))
                        .foregroundStyle(allSelected ? p.blue : p.title)
                        .padding(.horizontal, 11)
                        .padding(.vertical, 5)
                        .background(allSelected ? p.blueSoft : p.surface)
                        .clipShape(Capsule())
                        .overlay(
                            Capsule().stroke(allSelected ? p.blue : p.hairline, lineWidth: allSelected ? 1.2 : 1)
                        )
                }
                .buttonStyle(.plain)

                ForEach(Array(roadmap.lanes.enumerated()), id: \.element.id) { idx, lane in
                    let isSel = (selectedLaneId == lane.id)
                    let hue = Self.laneColor(lane.colorIndex == 0 ? idx : lane.colorIndex, dark: dark)
                    let errFg = p.roleBase(.error)
                    let chipBg: Color = isSel
                        ? p.blueSoft
                        : (lane.stalled ? errFg.opacity(dark ? 0.14 : 0.06) : p.surface)
                    let chipBorder: Color = isSel
                        ? p.blue
                        : (lane.stalled ? errFg.opacity(dark ? 0.55 : 0.42) : p.hairline)

                    Button {
                        selectedLaneId = isSel ? "" : lane.id
                    } label: {
                        HStack(spacing: 5) {
                            Circle()
                                .fill(hue)
                                .frame(width: 7, height: 7)
                            Text(lane.name)
                                .font(.system(size: 12.5, weight: isSel ? .semibold : .medium))
                                .foregroundStyle(isSel ? p.blue : p.title)
                                .lineLimit(1)
                            if lane.stalled {
                                Text(NSLocalizedString("roadmap_stalled_short", comment: ""))
                                    .font(.system(size: 10, weight: .bold))
                                    .foregroundStyle(errFg)
                                    .padding(.horizontal, 6)
                                    .padding(.vertical, 1.5)
                                    .background(errFg.opacity(dark ? 0.22 : 0.12))
                                    .clipShape(Capsule())
                                    .overlay(Capsule().stroke(errFg.opacity(0.45), lineWidth: 0.8))
                            }
                        }
                        .padding(.horizontal, 10)
                        .padding(.vertical, 5)
                        .background(chipBg)
                        .clipShape(Capsule())
                        .overlay(Capsule().stroke(chipBorder, lineWidth: isSel ? 1.2 : 1))
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, 10)
        }
    }

    // MARK: - Vertical Zoom Bar (exact match to RoadmapZoomBar.java)

    private func verticalZoomBar(palette p: ArkPalette) -> some View {
        VStack(spacing: 0) {
            Button {
                zoomScale = min(2.2, zoomScale + 0.2)
            } label: {
                Image(systemName: "plus")
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(p.title)
                    .frame(width: 36, height: 36)
            }
            .buttonStyle(.plain)

            ArkHairline().frame(width: 36)

            Button {
                zoomScale = max(0.75, zoomScale - 0.2)
            } label: {
                Image(systemName: "minus")
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(p.title)
                    .frame(width: 36, height: 36)
            }
            .buttonStyle(.plain)

            ArkHairline().frame(width: 36)

            Button {
                withAnimation(.easeOut(duration: 0.2)) { zoomScale = 1.0 }
            } label: {
                Image(systemName: "arrow.up.left.and.arrow.down.right")
                    .font(.system(size: 12.5, weight: .semibold))
                    .foregroundStyle(p.title)
                    .frame(width: 36, height: 36)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(NSLocalizedString("graph_zoom_fit", comment: ""))
        }
        .background(p.surface.opacity(0.96))
        .clipShape(RoundedRectangle(cornerRadius: 11))
        .overlay(RoundedRectangle(cornerRadius: 11).stroke(p.hairline, lineWidth: 1))
        .shadow(color: .black.opacity(scheme == .dark ? 0.35 : 0.10), radius: 5, y: 2)
    }

    // MARK: - Portrait Track Canvas Renderer (1:1 RoadmapTrackCanvas.java)

    private func drawPortraitTrackCanvas(
        ctx: inout GraphicsContext,
        size: CGSize,
        layout: RoadmapPortraitLayout,
        geom: RoadmapCanvasGeometry,
        selectedId: String,
        palette p: ArkPalette,
        dark: Bool
    ) {
        let plotH = max(size.height, geom.totalHeight)
        let errFg = p.roleBase(.error)
        let ownerFg = p.roleBase(.comment)
        let haloBg = p.surface

        // 1. Tinted lane columns + vertical dividers + subtle center rails
        for lane in geom.lanes {
            let hue = Self.laneColor(lane.colorIndex, dark: dark)
            let colRect = CGRect(x: lane.left, y: geom.headerH, width: lane.width, height: plotH - geom.headerH)
            ctx.fill(Path(colRect), with: .color(p.title.opacity(dark ? 0.035 : 0.018)))

            var divPath = Path()
            divPath.move(to: CGPoint(x: lane.left, y: 0))
            divPath.addLine(to: CGPoint(x: lane.left, y: plotH))
            ctx.stroke(divPath, with: .color(p.border.opacity(dark ? 0.55 : 0.65)), lineWidth: 1)

            var rail = Path()
            rail.move(to: CGPoint(x: lane.centerX, y: geom.headerH))
            rail.addLine(to: CGPoint(x: lane.centerX, y: geom.nowY))
            ctx.stroke(rail, with: .color(hue.opacity(dark ? 0.24 : 0.16)), lineWidth: 1.1)
        }
        if let lastLane = geom.lanes.last {
            var rightDiv = Path()
            rightDiv.move(to: CGPoint(x: lastLane.right, y: 0))
            rightDiv.addLine(to: CGPoint(x: lastLane.right, y: plotH))
            ctx.stroke(rightDiv, with: .color(p.border.opacity(dark ? 0.6 : 0.7)), lineWidth: 1)
        }

        // 2. Horizontal date band grid rules
        for b in geom.bands {
            var line = Path()
            line.move(to: CGPoint(x: geom.plotLeft, y: b.y))
            line.addLine(to: CGPoint(x: geom.plotRight, y: b.y))
            ctx.stroke(line, with: .color(p.border.opacity(dark ? 0.55 : 0.7)), lineWidth: 0.9)
        }

        // 3. Dashed `Now` horizon line + per-lane Now/Next closing text
        var nowRule = Path()
        nowRule.move(to: CGPoint(x: geom.plotLeft, y: geom.nowY))
        nowRule.addLine(to: CGPoint(x: geom.plotRight, y: geom.nowY))
        ctx.stroke(
            nowRule,
            with: .color(p.muted.opacity(dark ? 0.72 : 0.65)),
            style: StrokeStyle(lineWidth: 1.2, dash: [4, 4])
        )

        for lane in geom.lanes {
            let combined = [lane.nowText, lane.nextText].filter { !$0.isEmpty }.joined(separator: "\n")
            if !combined.isEmpty {
                let txt = Text(combined)
                    .font(.system(size: 10.5))
                    .foregroundColor(p.muted)
                let rect = CGRect(x: lane.left + 5, y: geom.nowY + 6, width: max(20, lane.width - 10), height: 76)
                ctx.draw(txt, in: rect)
            }
        }

        // 4. Unfinished tail segments down to `nowY` (active arrows vs red dashed stalled pause bars)
        var branchSlotCount: [String: Int] = [:]
        for tail in layout.tails {
            guard let last = geom.byId[tail.lastPointId] else { continue }
            var tx = last.x
            if tail.isBranch && !layout.singleLaneMode {
                let idx = (branchSlotCount[tail.laneId] ?? 0) + 1
                branchSlotCount[tail.laneId] = idx
                let maxShift = max(10.0, geom.laneW * 0.30)
                let shift = min(maxShift, 12.0 * CGFloat(idx))
                tx = last.x + (idx % 2 == 1 ? shift : -shift)
            }
            let startY = last.y + 6
            if tail.stalled {
                let endY = max(startY, geom.nowY - 13)
                var tPath = Path()
                appendCurve(to: &tPath, x1: last.x, y1: startY, x2: tx, y2: endY)
                ctx.stroke(
                    tPath,
                    with: .color(errFg.opacity(dark ? 0.85 : 0.78)),
                    style: StrokeStyle(lineWidth: tail.isBranch ? 2.1 : 3.0, lineCap: .round, dash: [5, 4])
                )
                // Red double vertical pause bars (`||`) right at `nowY`
                let barH: CGFloat = tail.isBranch ? 7.5 : 9.5
                let halfGap: CGFloat = tail.isBranch ? 2.3 : 2.8
                let cy = geom.nowY - barH * 0.5 - 1.0
                var bars = Path()
                bars.move(to: CGPoint(x: tx - halfGap, y: cy - barH * 0.5))
                bars.addLine(to: CGPoint(x: tx - halfGap, y: cy + barH * 0.5))
                bars.move(to: CGPoint(x: tx + halfGap, y: cy - barH * 0.5))
                bars.addLine(to: CGPoint(x: tx + halfGap, y: cy + barH * 0.5))
                ctx.stroke(bars, with: .color(errFg.opacity(0.95)), style: StrokeStyle(lineWidth: tail.isBranch ? 2.0 : 2.4, lineCap: .round))
            } else if tail.isBranch {
                let hue = Self.laneColor(tail.colorIndex, dark: dark)
                let endY = max(startY, geom.nowY - 4)
                var tPath = Path()
                appendCurve(to: &tPath, x1: last.x, y1: startY, x2: tx, y2: endY)
                ctx.stroke(
                    tPath,
                    with: .color(hue.opacity(0.82)),
                    style: StrokeStyle(lineWidth: 2.0, lineCap: .round, dash: [4, 4])
                )
                var chev = Path()
                chev.move(to: CGPoint(x: tx - 4.0, y: geom.nowY - 8.0))
                chev.addLine(to: CGPoint(x: tx, y: geom.nowY - 1.5))
                chev.addLine(to: CGPoint(x: tx + 4.0, y: geom.nowY - 8.0))
                ctx.stroke(chev, with: .color(hue.opacity(0.9)), style: StrokeStyle(lineWidth: 1.9, lineCap: .round, lineJoin: .round))
            } else {
                let hue = Self.laneColor(tail.colorIndex, dark: dark)
                var tPath = Path()
                tPath.move(to: CGPoint(x: tx, y: startY))
                tPath.addLine(to: CGPoint(x: tx, y: max(startY, geom.nowY - 5)))
                ctx.stroke(tPath, with: .color(hue.opacity(0.92)), style: StrokeStyle(lineWidth: 3.0, lineCap: .round))

                var arrow = Path()
                arrow.move(to: CGPoint(x: tx, y: geom.nowY - 1.0))
                arrow.addLine(to: CGPoint(x: tx - 5.0, y: geom.nowY - 8.5))
                arrow.addLine(to: CGPoint(x: tx + 5.0, y: geom.nowY - 8.5))
                arrow.closeSubpath()
                ctx.fill(arrow, with: .color(hue))
            }
        }

        // 5. Causal edges (unlinked faint dashed first, confirmed main solid on top)
        for edge in layout.edges {
            guard let from = geom.byId[edge.fromId], let to = geom.byId[edge.toId] else { continue }
            let hue = Self.laneColor(edge.colorIndex, dark: dark)
            var ePath = Path()
            appendCurve(to: &ePath, x1: from.x, y1: from.y, x2: to.x, y2: to.y)
            let alpha = edge.linked ? (dark ? 0.92 : 0.88) : (dark ? 0.42 : 0.36)
            let style = edge.linked
                ? StrokeStyle(lineWidth: edge.isMain ? 2.8 : 1.9, lineCap: .round, lineJoin: .round)
                : StrokeStyle(lineWidth: 1.7, lineCap: .round, dash: [4, 4])
            ctx.stroke(ePath, with: .color(hue.opacity(alpha)), style: style)
        }

        // 6. Web/Android markers + owner badge + centered multi-line halo labels
        for n in geom.nodes {
            let hue = Self.laneColor(n.placed.colorIndex, dark: dark)
            let isSelected = (n.placed.point.id == selectedId)

            if isSelected {
                let glowRect = CGRect(x: n.x - 9.5, y: n.y - 9.5, width: 19, height: 19)
                ctx.fill(Path(ellipseIn: glowRect), with: .color(p.blue.opacity(dark ? 0.32 : 0.22)))
            }

            drawMarker(
                ctx: &ctx,
                kind: n.placed.point.displayKind,
                x: n.x,
                y: n.y,
                hue: hue,
                haloBg: haloBg,
                errFg: errFg
            )

            if n.placed.point.owner {
                let owTxt = Text(NSLocalizedString("roadmap_owner_short", comment: ""))
                    .font(.system(size: 9.5, weight: .semibold))
                    .foregroundColor(ownerFg)
                ctx.draw(owTxt, at: CGPoint(x: n.x, y: n.y - 12.5), anchor: .center)
            }

            // Centered wrapped lines below marker with subtle surface halo pill so tracks never obscure text
            for (li, lineStr) in n.labelLines.enumerated() {
                let ly = n.labelTop + CGFloat(li) * n.lineH + n.lineH * 0.5
                let labelText = Text(lineStr)
                    .font(.system(size: 11.5, weight: isSelected ? .semibold : .regular))
                    .foregroundColor(isSelected ? p.blue : p.title)
                let resolved = ctx.resolve(labelText)
                let mSize = resolved.measure(in: CGSize(width: n.hit.width, height: n.lineH + 4))
                let pillRect = CGRect(
                    x: n.x - mSize.width * 0.5 - 2.5,
                    y: ly - mSize.height * 0.5 - 0.5,
                    width: mSize.width + 5,
                    height: mSize.height + 1
                )
                ctx.fill(Path(roundedRect: pillRect, cornerRadius: 3), with: .color(p.canvas.opacity(0.84)))
                ctx.draw(resolved, at: CGPoint(x: n.x, y: ly), anchor: .center)
            }
        }

        // 7. Top Lane Headers (tinted column header + 2.6pt top colored stripe + bold name + stalled pill)
        let hdrBgRect = CGRect(x: geom.plotLeft, y: 0, width: geom.plotRight - geom.plotLeft, height: geom.headerH)
        ctx.fill(Path(hdrBgRect), with: .color(p.chrome))
        for lane in geom.lanes {
            let hue = Self.laneColor(lane.colorIndex, dark: dark)
            let cellRect = CGRect(x: lane.left, y: 0, width: lane.width, height: geom.headerH)
            let fillCol = lane.stalled
                ? errFg.opacity(dark ? 0.14 : 0.065)
                : hue.opacity(dark ? 0.14 : 0.075)
            ctx.fill(Path(cellRect), with: .color(fillCol))

            let barRect = CGRect(x: lane.left + 0.5, y: 0, width: lane.width - 1.0, height: 2.8)
            ctx.fill(Path(barRect), with: .color(lane.stalled ? errFg : hue.opacity(dark ? 0.9 : 0.8)))

            var hDiv = Path()
            hDiv.move(to: CGPoint(x: lane.left, y: 0))
            hDiv.addLine(to: CGPoint(x: lane.left, y: geom.headerH))
            ctx.stroke(hDiv, with: .color(p.border.opacity(0.6)), lineWidth: 1)

            let titleTxt = Text(lane.name)
                .font(.system(size: 12.5, weight: .bold))
                .foregroundColor(hue)
            let titleRect = CGRect(
                x: lane.left + 6,
                y: 6,
                width: max(20, lane.width - 12),
                height: lane.stalled ? 22 : (geom.headerH - 10)
            )
            ctx.draw(titleTxt, in: titleRect)

            if lane.stalled {
                let badgeStr = NSLocalizedString("roadmap_stalled_short", comment: "")
                let badgeText = Text(badgeStr)
                    .font(.system(size: 9.5, weight: .bold))
                    .foregroundColor(errFg)
                let resolved = ctx.resolve(badgeText)
                let bSize = resolved.measure(in: CGSize(width: lane.width - 12, height: 18))
                let pillW = min(lane.width - 12, bSize.width + 12)
                let pillRect = CGRect(x: lane.left + 6, y: geom.headerH - 22, width: pillW, height: 16)
                ctx.fill(Path(roundedRect: pillRect, cornerRadius: 8), with: .color(errFg.opacity(dark ? 0.22 : 0.12)))
                ctx.stroke(Path(roundedRect: pillRect, cornerRadius: 8), with: .color(errFg.opacity(0.45)), lineWidth: 0.9)
                ctx.draw(resolved, at: CGPoint(x: pillRect.midX, y: pillRect.midY), anchor: .center)
            }
        }
        var hdrBottom = Path()
        hdrBottom.move(to: CGPoint(x: geom.plotLeft, y: geom.headerH))
        hdrBottom.addLine(to: CGPoint(x: geom.plotRight, y: geom.headerH))
        ctx.stroke(hdrBottom, with: .color(p.border.opacity(0.8)), lineWidth: 1)

        // 8. Left chronological date axis column + top-left corner cap
        let axRect = CGRect(x: 0, y: 0, width: geom.axisW, height: plotH)
        ctx.fill(Path(axRect), with: .color(p.chrome))
        var axRule = Path()
        axRule.move(to: CGPoint(x: geom.axisW, y: 0))
        axRule.addLine(to: CGPoint(x: geom.axisW, y: plotH))
        ctx.stroke(axRule, with: .color(p.border.opacity(0.8)), lineWidth: 1)

        var cornerBottom = Path()
        cornerBottom.move(to: CGPoint(x: 0, y: geom.headerH))
        cornerBottom.addLine(to: CGPoint(x: geom.axisW, y: geom.headerH))
        ctx.stroke(cornerBottom, with: .color(p.border.opacity(0.8)), lineWidth: 1)

        for b in geom.bands {
            var tick = Path()
            tick.move(to: CGPoint(x: geom.axisW - 4, y: b.y))
            tick.addLine(to: CGPoint(x: geom.axisW, y: b.y))
            ctx.stroke(tick, with: .color(p.border.opacity(0.8)), lineWidth: 1)

            let parts = b.label.components(separatedBy: " – ")
            if parts.count == 2 {
                let t1 = Text(parts[0]).font(.system(size: 9.5, design: .monospaced)).foregroundColor(p.muted)
                let t2 = Text(parts[1]).font(.system(size: 9.5, design: .monospaced)).foregroundColor(p.muted)
                ctx.draw(t1, at: CGPoint(x: geom.axisW * 0.5, y: b.y + 8), anchor: .center)
                ctx.draw(t2, at: CGPoint(x: geom.axisW * 0.5, y: b.y + 19), anchor: .center)
            } else {
                let t1 = Text(b.label).font(.system(size: 9.5, design: .monospaced)).foregroundColor(p.muted)
                ctx.draw(t1, at: CGPoint(x: geom.axisW * 0.5, y: b.y + 11), anchor: .center)
            }
        }

        let nowAxisText = Text(NSLocalizedString("roadmap_now_axis", comment: ""))
            .font(.system(size: 10.5, weight: .semibold))
            .foregroundColor(p.blue)
        ctx.draw(nowAxisText, at: CGPoint(x: geom.axisW * 0.5, y: geom.nowY + 8), anchor: .center)
    }

    private func drawMarker(
        ctx: inout GraphicsContext,
        kind: String,
        x: CGFloat,
        y: CGFloat,
        hue: Color,
        haloBg: Color,
        errFg: Color
    ) {
        switch kind.lowercased() {
        case "turn":
            let r: CGFloat = 6.0
            var d = Path()
            d.move(to: CGPoint(x: x, y: y - r))
            d.addLine(to: CGPoint(x: x + r, y: y))
            d.addLine(to: CGPoint(x: x, y: y + r))
            d.addLine(to: CGPoint(x: x - r, y: y))
            d.closeSubpath()
            ctx.fill(d, with: .color(hue))
            ctx.stroke(d, with: .color(haloBg), lineWidth: 1.8)
        case "merge":
            let outer = CGRect(x: x - 5.6, y: y - 5.6, width: 11.2, height: 11.2)
            let inner = CGRect(x: x - 2.4, y: y - 2.4, width: 4.8, height: 4.8)
            ctx.fill(Path(ellipseIn: outer), with: .color(haloBg))
            ctx.stroke(Path(ellipseIn: outer), with: .color(hue), lineWidth: 2.0)
            ctx.fill(Path(ellipseIn: inner), with: .color(hue))
        case "start":
            let rect = CGRect(x: x - 5.0, y: y - 5.0, width: 10.0, height: 10.0)
            ctx.fill(Path(ellipseIn: rect), with: .color(haloBg))
            ctx.stroke(Path(ellipseIn: rect), with: .color(hue), lineWidth: 2.2)
        case "fail":
            let rect = CGRect(x: x - 5.2, y: y - 5.2, width: 10.4, height: 10.4)
            ctx.fill(Path(ellipseIn: rect), with: .color(haloBg))
            ctx.stroke(Path(ellipseIn: rect), with: .color(errFg), lineWidth: 1.8)
            var xMark = Path()
            xMark.move(to: CGPoint(x: x - 2.3, y: y - 2.3))
            xMark.addLine(to: CGPoint(x: x + 2.3, y: y + 2.3))
            xMark.move(to: CGPoint(x: x + 2.3, y: y - 2.3))
            xMark.addLine(to: CGPoint(x: x - 2.3, y: y + 2.3))
            ctx.stroke(xMark, with: .color(errFg), style: StrokeStyle(lineWidth: 1.7, lineCap: .round))
        default:
            let rect = CGRect(x: x - 5.0, y: y - 5.0, width: 10.0, height: 10.0)
            ctx.fill(Path(ellipseIn: rect), with: .color(hue))
            ctx.stroke(Path(ellipseIn: rect), with: .color(haloBg), lineWidth: 1.8)
        }
    }

    private func appendCurve(to path: inout Path, x1: CGFloat, y1: CGFloat, x2: CGFloat, y2: CGFloat) {
        if abs(x1 - x2) < 1.0 {
            path.move(to: CGPoint(x: x1, y: y1))
            path.addLine(to: CGPoint(x: x2, y: y2))
            return
        }
        let dy = y2 - y1
        let bend = min(34.0, max(14.0, abs(dy) * 0.45))
        let midY = y2 - (dy >= 0 ? bend : -bend)
        path.move(to: CGPoint(x: x1, y: y1))
        path.addCurve(to: CGPoint(x: x2, y: y2), control1: CGPoint(x: x1, y: midY), control2: CGPoint(x: x2, y: midY))
    }

    // MARK: - Inline Bottom Point Detail Card (matches t0899_03_phone_light_main_detail.png)

    private func pointDetailDrawer(_ pt: RoadmapDocument.Point, palette p: ArkPalette, dark: Bool) -> some View {
        let laneObj = roadmap.lanes.first(where: { $0.id == pt.lane || $0.name == pt.lane })
        let laneIdx = roadmap.lanes.firstIndex(where: { $0.id == laneObj?.id }) ?? 0
        let laneName = laneObj?.name ?? pt.lane
        let hue = Self.laneColor(laneObj?.colorIndex ?? laneIdx, dark: dark)
        let isStalled = pt.stalled || (laneObj?.stalled == true)
        let stalledDays = max(1, laneObj?.stalledDays ?? 1)
        let errFg = p.roleBase(.error)

        return VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .top, spacing: 10) {
                Text(pt.label)
                    .font(.system(size: 16.5, weight: .bold))
                    .foregroundStyle(p.title)
                    .fixedSize(horizontal: false, vertical: true)
                Spacer()
                Button {
                    selectedPoint = nil
                } label: {
                    Image(systemName: "xmark")
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(p.muted)
                        .frame(width: 28, height: 28)
                        .background(p.pillBg)
                        .clipShape(Circle())
                }
                .buttonStyle(.plain)
            }

            HStack(spacing: 6) {
                Circle().fill(hue).frame(width: 7, height: 7)
                Text("\(laneName) · \(pt.date) · \(Self.localizedKind(pt.displayKind))")
                    .font(.system(size: 13))
                    .foregroundStyle(p.muted)
                    .lineLimit(1)
            }

            if isStalled {
                HStack(spacing: 7) {
                    Text(NSLocalizedString("roadmap_stalled_short", comment: ""))
                        .font(.system(size: 11, weight: .bold))
                        .foregroundStyle(errFg)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 2.5)
                        .background(errFg.opacity(dark ? 0.22 : 0.12))
                        .clipShape(Capsule())
                        .overlay(Capsule().stroke(errFg.opacity(0.45), lineWidth: 0.9))

                    Text(String(format: NSLocalizedString("map_stalled_days", comment: ""), stalledDays))
                        .font(.system(size: 12.5, weight: .medium))
                        .foregroundStyle(errFg)
                }
            }

            if !pt.note.isEmpty {
                Text(pt.note)
                    .font(.system(size: 13.5))
                    .foregroundStyle(p.body)
                    .fixedSize(horizontal: false, vertical: true)
            }

            if !pt.unitUids.isEmpty {
                Text(NSLocalizedString("map_linked_units", comment: ""))
                    .font(.system(size: 12.5, weight: .semibold))
                    .foregroundStyle(p.muted)
                    .padding(.top, 2)

                ForEach(pt.unitUids, id: \.self) { uid in
                    Button {
                        selectedPoint = nil
                        onOpenUnit(uid)
                    } label: {
                        HStack(spacing: 8) {
                            Text(uid)
                                .font(.system(size: 13.5, weight: .bold, design: .monospaced))
                                .foregroundStyle(p.blue)
                            Spacer()
                            Image(systemName: "chevron.right")
                                .font(.system(size: 12, weight: .semibold))
                                .foregroundStyle(p.blue)
                        }
                        .padding(.horizontal, 12)
                        .padding(.vertical, 9)
                        .background(p.blueSoft)
                        .clipShape(RoundedRectangle(cornerRadius: 10))
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .background(p.surface)
    }

    // MARK: - Roadmap Legend / Info Sheet (`说明`)

    private func roadmapLegendSheet(palette p: ArkPalette, dark: Bool) -> some View {
        NavigationStack {
            List {
                Section(NSLocalizedString("roadmap_info_title", comment: "")) {
                    legendRow(kind: "start", label: NSLocalizedString("roadmap_kind_start", comment: ""), color: p.blue, palette: p)
                    legendRow(kind: "ok", label: NSLocalizedString("roadmap_kind_ok", comment: ""), color: Self.laneColor(1, dark: dark), palette: p)
                    legendRow(kind: "turn", label: NSLocalizedString("roadmap_kind_turn", comment: ""), color: Self.laneColor(3, dark: dark), palette: p)
                    legendRow(kind: "merge", label: NSLocalizedString("roadmap_kind_merge", comment: ""), color: Self.laneColor(2, dark: dark), palette: p)
                    legendRow(kind: "fail", label: NSLocalizedString("roadmap_kind_fail", comment: ""), color: p.roleBase(.error), palette: p)
                }
            }
            .navigationTitle(NSLocalizedString("roadmap_info_title", comment: ""))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(NSLocalizedString("action_done", comment: "")) {
                        showLegendSheet = false
                    }
                }
            }
        }
        .presentationDetents([.medium])
    }

    private func legendRow(kind: String, label: String, color: Color, palette p: ArkPalette) -> some View {
        HStack(spacing: 12) {
            Canvas { ctx, size in
                var c = ctx
                drawMarker(
                    ctx: &c,
                    kind: kind,
                    x: size.width * 0.5,
                    y: size.height * 0.5,
                    hue: color,
                    haloBg: p.surface,
                    errFg: p.roleBase(.error)
                )
            }
            .frame(width: 24, height: 24)

            Text(label)
                .font(.system(size: 14.5, weight: .medium))
                .foregroundStyle(p.title)
        }
    }
}

/// Pure geometry layout computed from `RoadmapPortraitLayout` (exact port of `RoadmapTrackCanvas.rebuild`).
private struct RoadmapCanvasGeometry {
    struct LaneGeom {
        let index: Int
        let laneId: String
        let name: String
        let nowText: String
        let nextText: String
        let left: CGFloat
        let right: CGFloat
        let width: CGFloat
        let centerX: CGFloat
        let colorIndex: Int
        let stalled: Bool
    }

    struct BandGeom {
        let y: CGFloat
        let label: String
    }

    struct NodeGeom {
        let placed: RoadmapPortraitLayout.PlacedPoint
        let x: CGFloat
        let y: CGFloat
        let labelTop: CGFloat
        let lineH: CGFloat
        let labelLines: [String]
        let hit: CGRect
    }

    let axisW: CGFloat
    let plotLeft: CGFloat
    let plotRight: CGFloat
    let laneW: CGFloat
    let headerH: CGFloat
    let nowY: CGFloat
    let contentWidth: CGFloat
    let totalHeight: CGFloat
    let lanes: [LaneGeom]
    let bands: [BandGeom]
    let nodes: [NodeGeom]
    let byId: [String: NodeGeom]

    func hitTest(_ pt: CGPoint) -> RoadmapDocument.Point? {
        for n in nodes {
            if n.hit.contains(pt) {
                return n.placed.point
            }
        }
        return nil
    }

    static func build(
        layout: RoadmapPortraitLayout,
        viewportWidth: CGFloat,
        zoomScale: CGFloat
    ) -> RoadmapCanvasGeometry {
        let axisW: CGFloat = 44
        let plotLeft = axisW
        let tracks = max(1, layout.columns.count)
        let minLaneW: CGFloat = 116 * zoomScale
        let laneW = max(minLaneW, (viewportWidth - plotLeft - 4) / CGFloat(tracks))
        let plotRight = plotLeft + laneW * CGFloat(tracks)
        let contentWidth = max(viewportWidth, plotRight + 4)

        let anyStalled = layout.columns.contains(where: \.stalled)
        let headerH: CGFloat = anyStalled ? 52 : 38

        var lanes: [LaneGeom] = []
        for (i, col) in layout.columns.enumerated() {
            let left = plotLeft + CGFloat(i) * laneW
            let nowStr = col.now.isEmpty ? "" : String(format: NSLocalizedString("roadmap_now_prefix", comment: ""), col.now)
            let nextStr = col.next.isEmpty ? "" : String(format: NSLocalizedString("roadmap_next_prefix", comment: ""), col.next)
            lanes.append(LaneGeom(
                index: i,
                laneId: col.laneId,
                name: col.name,
                nowText: nowStr,
                nextText: nextStr,
                left: left,
                right: left + laneW,
                width: laneW,
                centerX: left + laneW * 0.5,
                colorIndex: col.colorIndex == 0 ? i : col.colorIndex,
                stalled: col.stalled
            ))
        }

        let bandCount = max(1, layout.bands.count)
        var maxSlot = [Int](repeating: 0, count: bandCount)
        var bandHasPoints = [Bool](repeating: false, count: bandCount)
        var wrappedById: [String: [String]] = [:]
        let maxCharsPerLine = max(6, Int((laneW - 14) / 11.2))
        let lineH: CGFloat = 15.0

        for pp in layout.points {
            let b = max(0, min(bandCount - 1, pp.bandIndex))
            bandHasPoints[b] = true
            if pp.slotIndex > maxSlot[b] { maxSlot[b] = pp.slotIndex }
            wrappedById[pp.point.id] = wrapLabel(pp.point.label, maxUnits: maxCharsPerLine)
        }

        let topPad: CGFloat = 15
        let labelGap: CGFloat = 9
        let bottomPad: CGFloat = 10
        let minBandH: CGFloat = 34
        var y = headerH
        var bands: [BandGeom] = []
        var nodes: [NodeGeom] = []
        var byId: [String: NodeGeom] = [:]

        for b in 0..<bandCount {
            guard bandHasPoints[b] else { continue }
            let bandStart = y
            let bLabel = b < layout.bands.count ? layout.bands[b].label : ""
            bands.append(BandGeom(y: bandStart, label: bLabel))
            y += 4

            for s in 0...maxSlot[b] {
                var slotH: CGFloat = 0
                for pp in layout.points where pp.bandIndex == b && pp.slotIndex == s {
                    let lines = wrappedById[pp.point.id] ?? [pp.point.label]
                    let ownerBonus: CGFloat = pp.point.owner ? 10 : 0
                    let h = topPad + ownerBonus + labelGap + CGFloat(lines.count) * lineH + bottomPad
                    slotH = max(slotH, h)
                }
                guard slotH > 0 else { continue }

                for pp in layout.points where pp.bandIndex == b && pp.slotIndex == s {
                    let track = max(0, min(lanes.count - 1, pp.trackIndex))
                    let lane = lanes[track]
                    let ownerBonus: CGFloat = pp.point.owner ? 10 : 0
                    let nodeY = y + topPad + ownerBonus
                    let lines = wrappedById[pp.point.id] ?? [pp.point.label]
                    let labelTop = nodeY + labelGap
                    let labelH = CGFloat(lines.count) * lineH
                    let hit = CGRect(
                        x: lane.left + 2,
                        y: nodeY - 14,
                        width: lane.width - 4,
                        height: (labelTop + labelH + 8) - (nodeY - 14)
                    )
                    let g = NodeGeom(
                        placed: pp,
                        x: lane.centerX,
                        y: nodeY,
                        labelTop: labelTop,
                        lineH: lineH,
                        labelLines: lines,
                        hit: hit
                    )
                    nodes.append(g)
                    byId[pp.point.id] = g
                }
                y += slotH
            }
            if y < bandStart + minBandH { y = bandStart + minBandH }
        }

        let nowY = y + 32
        let hasNowNext = lanes.contains(where: { !$0.nowText.isEmpty || !$0.nextText.isEmpty })
        let nowBlockH: CGFloat = hasNowNext ? 54 : 26
        let totalHeight = nowY + nowBlockH + 16

        return RoadmapCanvasGeometry(
            axisW: axisW,
            plotLeft: plotLeft,
            plotRight: plotRight,
            laneW: laneW,
            headerH: headerH,
            nowY: nowY,
            contentWidth: contentWidth,
            totalHeight: totalHeight,
            lanes: lanes,
            bands: bands,
            nodes: nodes,
            byId: byId
        )
    }

    /// Web-style label wrapper: CJK chars weight 1.0 unit, ASCII chars weight 0.56 unit, never ellipsizes.
    private static func wrapLabel(_ text: String, maxUnits: Int) -> [String] {
        let limit = Double(max(6, maxUnits))
        var lines: [String] = []
        var current = ""
        var width: Double = 0

        for ch in text {
            let w: Double = ch.isASCII ? 0.56 : 1.0
            if !current.isEmpty && width + w > limit {
                lines.append(current.trimmingCharacters(in: .whitespaces))
                current = ""
                width = 0
                if ch == " " { continue }
            }
            current.append(ch)
            width += w
        }
        if !current.isEmpty {
            lines.append(current.trimmingCharacters(in: .whitespaces))
        }
        return lines.isEmpty ? [""] : lines
    }
}

// MARK: - ForceGraphWebView (1:1 bridge to bundled Android App/Resources/force/*)

#if canImport(UIKit)
public struct ForceGraphWebView: UIViewRepresentable {
    public let snapshotJSON: String?
    public let layoutMode: String
    public let isDark: Bool
    public let projectId: String
    public let userName: String
    public let readOnly: Bool
    public let onOpenUnit: (String) -> Void

    public func makeCoordinator() -> Coordinator {
        Coordinator(parent: self)
    }

    public func makeUIView(context: Context) -> WKWebView {
        let cfg = WKWebViewConfiguration()
        let schemeHandler = ForceAssetSchemeHandler(isDark: isDark)
        context.coordinator.schemeHandler = schemeHandler
        cfg.setURLSchemeHandler(schemeHandler, forURLScheme: "ark-force")
        cfg.userContentController.add(WeakForceMessageHandler(delegate: context.coordinator), name: "arkForce")

        // Bridge Android's MessageChannel handshake in bridge.js to WKScriptMessageHandler
        let bridgeScript = """
        (function() {
            if (window.__arkForceConnected) return;
            window.__arkForceConnected = true;
            const ch = new MessageChannel();
            window.__arkForceHostPort = ch.port1;
            ch.port1.onmessage = function(ev) {
                try {
                    window.webkit.messageHandlers.arkForce.postMessage(String(ev.data));
                } catch (_) {}
            };
            window.postMessage("ark-force-connect", "*", [ch.port2]);
        })();
        """
        cfg.userContentController.addUserScript(WKUserScript(
            source: bridgeScript,
            injectionTime: .atDocumentEnd,
            forMainFrameOnly: true
        ))

        let wv = WKWebView(frame: .zero, configuration: cfg)
        wv.navigationDelegate = context.coordinator
        wv.isOpaque = false
        let bg = isDark ? UIColor(red: 0.06, green: 0.08, blue: 0.11, alpha: 1) : UIColor(red: 0.96, green: 0.97, blue: 0.98, alpha: 1)
        wv.backgroundColor = bg
        wv.scrollView.backgroundColor = bg
        wv.scrollView.isScrollEnabled = false
        context.coordinator.webView = wv

        if let url = URL(string: "ark-force://local/index.html") {
            wv.load(URLRequest(url: url))
        }
        return wv
    }

    public func updateUIView(_ uiView: WKWebView, context: Context) {
        context.coordinator.parent = self
        context.coordinator.schemeHandler?.isDark = isDark
        let bg = isDark ? UIColor(red: 0.06, green: 0.08, blue: 0.11, alpha: 1) : UIColor(red: 0.96, green: 0.97, blue: 0.98, alpha: 1)
        uiView.backgroundColor = bg
        uiView.scrollView.backgroundColor = bg
        context.coordinator.pushRenderIfReady()
        if context.coordinator.lastLayout != layoutMode {
            context.coordinator.lastLayout = layoutMode
            if context.coordinator.isReady {
                uiView.evaluateJavaScript("window.arkForce && window.arkForce.setLayout && window.arkForce.setLayout('\(layoutMode)')")
            }
        }
    }

    public final class Coordinator: NSObject, WKScriptMessageHandler, WKNavigationDelegate {
        var parent: ForceGraphWebView
        weak var webView: WKWebView?
        fileprivate weak var schemeHandler: ForceAssetSchemeHandler?
        var isReady = false
        var lastRenderedKey = ""
        var lastLayout = "force"

        init(parent: ForceGraphWebView) {
            self.parent = parent
        }

        public func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
            // Ensure MessageChannel handshake completed and probe renderer readiness (mirrors Android ForceSurface.onPageFinished)
            let handshake = """
            (function() {
                if (!window.__arkForceConnected) {
                    window.__arkForceConnected = true;
                    const ch = new MessageChannel();
                    window.__arkForceHostPort = ch.port1;
                    ch.port1.onmessage = function(ev) {
                        try { window.webkit.messageHandlers.arkForce.postMessage(String(ev.data)); } catch (_) {}
                    };
                    window.postMessage("ark-force-connect", "*", [ch.port2]);
                }
                return Boolean(window.arkForce && typeof window.arkForce.render === "function");
            })();
            """
            webView.evaluateJavaScript(handshake) { [weak self] val, _ in
                guard let self = self else { return }
                if let ready = val as? Bool, ready {
                    self.isReady = true
                    self.pushRenderIfReady()
                }
            }
        }

        public func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {
            guard let raw = message.body as? String,
                  let data = raw.data(using: .utf8),
                  let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                  let type = obj["type"] as? String else { return }

            if type == "ready" {
                isReady = true
                pushRenderIfReady()
            } else if type == "open" || type == "openUnit" || type == "nodeOpen" {
                if let uid = (obj["uid"] as? String) ?? (obj["id"] as? String), !uid.isEmpty {
                    DispatchQueue.main.async {
                        self.parent.onOpenUnit(uid)
                    }
                }
            }
        }

        func pushRenderIfReady() {
            guard isReady, let wv = webView, let rawSnap = parent.snapshotJSON,
                  let snapData = rawSnap.data(using: .utf8),
                  let snapObj = try? JSONSerialization.jsonObject(with: snapData) as? [String: Any] else { return }

            let renderKey = "\(parent.projectId)|\(parent.isDark)|\(rawSnap.count)"
            guard renderKey != lastRenderedKey else { return }
            lastRenderedKey = renderKey

            let nodes = snapObj["nodes"] ?? snapObj["units"] ?? []
            let edges = snapObj["edges"] ?? snapObj["links"] ?? []
            let lang = Locale.preferredLanguages.first?.lowercased().hasPrefix("zh") == true ? "zh" : "en"
            let winH = wv.bounds.height > 100 ? Double(wv.bounds.height) : 640.0
            let payload: [String: Any] = [
                "nodes": nodes,
                "edges": edges,
                "key": parent.projectId,
                "selected": "",
                "compact": false,
                "layout": parent.layoutMode,
                "dark": parent.isDark,
                "lang": lang,
                "user": parent.userName,
                "project": parent.projectId,
                "readOnly": parent.readOnly,
                "windowHeightDp": winH,
            ]
            guard let jsonData = try? JSONSerialization.data(withJSONObject: payload),
                  var jsonStr = String(data: jsonData, encoding: .utf8) else { return }
            jsonStr = jsonStr
                .replacingOccurrences(of: "\u{2028}", with: "\\u2028")
                .replacingOccurrences(of: "\u{2029}", with: "\\u2029")
            let themeStr = parent.isDark ? "dark" : "light"
            let bgHex = parent.isDark ? "#0f141c" : "#f5f6f8"
            let fgHex = parent.isDark ? "#e8eef6" : "#0f172a"
            let js = """
            (function(){
                document.documentElement.setAttribute('data-theme', '\(themeStr)');
                document.documentElement.style.background = '\(bgHex)';
                document.documentElement.style.colorScheme = '\(themeStr)';
                if (document.body) {
                    document.body.style.background = '\(bgHex)';
                    document.body.style.color = '\(fgHex)';
                }
                if (window.arkForce && window.arkForce.render) {
                    window.arkForce.render(\(jsonStr));
                }
            })();
            """
            wv.evaluateJavaScript(js)
        }
    }
}

private final class WeakForceMessageHandler: NSObject, WKScriptMessageHandler {
    weak var delegate: WKScriptMessageHandler?
    init(delegate: WKScriptMessageHandler) { self.delegate = delegate }
    func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {
        delegate?.userContentController(userContentController, didReceive: message)
    }
}

/// Serves bundled `App/Resources/force/*` offline assets under `ark-force://local/...`
/// and transparently gunzips `.gz` siblings (`force.css.gz`, `renderer.js.gz`) using system `zlib`.
fileprivate final class ForceAssetSchemeHandler: NSObject, WKURLSchemeHandler {
    var isDark: Bool

    init(isDark: Bool) {
        self.isDark = isDark
    }

    func webView(_ webView: WKWebView, start urlSchemeTask: WKURLSchemeTask) {
        guard let url = urlSchemeTask.request.url else {
            urlSchemeTask.didFailWithError(URLError(.badURL))
            return
        }
        let relName = url.path.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        guard !relName.isEmpty, !relName.contains("..") else {
            respondNotFound(url: url, task: urlSchemeTask)
            return
        }

        // Bare MIME type (never append `; charset=utf-8` to URLResponse.mimeType, which makes WebKit render HTML as plain text)
        let mime: String = {
            if relName.hasSuffix(".html") { return "text/html" }
            if relName.hasSuffix(".js") { return "text/javascript" }
            if relName.hasSuffix(".css") { return "text/css" }
            if relName.hasSuffix(".json") { return "application/json" }
            if relName.hasSuffix(".svg") { return "image/svg+xml" }
            if relName.hasSuffix(".woff2") { return "font/woff2" }
            return "application/octet-stream"
        }()

        guard var rawData = loadBundledForceAsset(name: relName) else {
            respondNotFound(url: url, task: urlSchemeTask)
            return
        }

        if relName.hasSuffix(".html"), var html = String(data: rawData, encoding: .utf8) {
            if isDark {
                html = html
                    .replacingOccurrences(of: "data-theme=\"light\"", with: "data-theme=\"dark\"")
                    .replacingOccurrences(of: "</head>", with: "<style>html,body{background:#0f141c;color:#e8eef6;color-scheme:dark}</style></head>")
            }
            html = html.replacingOccurrences(of: "<html ", with: "<html class=\"ark-simple-map\" ")
            rawData = Data(html.utf8)
        }

        let isText = mime.hasPrefix("text/") || mime == "application/json"
        let contentType = isText ? "\(mime); charset=utf-8" : mime
        let response: URLResponse = HTTPURLResponse(
            url: url,
            statusCode: 200,
            httpVersion: "HTTP/1.1",
            headerFields: [
                "Content-Type": contentType,
                "Content-Length": "\(rawData.count)",
                "Cache-Control": "no-store",
            ]
        ) ?? URLResponse(url: url, mimeType: mime, expectedContentLength: rawData.count, textEncodingName: isText ? "utf-8" : nil)
        urlSchemeTask.didReceive(response)
        urlSchemeTask.didReceive(rawData)
        urlSchemeTask.didFinish()
    }

    func webView(_ webView: WKWebView, stop urlSchemeTask: WKURLSchemeTask) {}

    private func respondNotFound(url: URL, task: WKURLSchemeTask) {
        let resp = HTTPURLResponse(url: url, statusCode: 404, httpVersion: "HTTP/1.1", headerFields: nil)!
        task.didReceive(resp)
        task.didFinish()
    }

    private func loadBundledForceAsset(name: String) -> Data? {
        let bundle = Bundle.main
        if let direct = bundle.url(forResource: name, withExtension: nil, subdirectory: "force"),
           let data = try? Data(contentsOf: direct) {
            return data
        }
        if let gz = bundle.url(forResource: name + ".gz", withExtension: nil, subdirectory: "force"),
           let compressed = try? Data(contentsOf: gz),
           let inflated = Self.gunzip(compressed) {
            return inflated
        }
        if let flat = bundle.url(forResource: name, withExtension: nil),
           let data = try? Data(contentsOf: flat) {
            return data
        }
        if let flatGz = bundle.url(forResource: name + ".gz", withExtension: nil),
           let compressed = try? Data(contentsOf: flatGz),
           let inflated = Self.gunzip(compressed) {
            return inflated
        }
        return nil
    }

    private static func gunzip(_ input: Data) -> Data? {
        guard !input.isEmpty else { return Data() }
        var stream = z_stream()
        var status = inflateInit2_(&stream, 16 + MAX_WBITS, ZLIB_VERSION, Int32(MemoryLayout<z_stream>.size))
        guard status == Z_OK else { return nil }
        defer { inflateEnd(&stream) }

        var output = Data(capacity: input.count * 3)
        let chunkSize = 65_536
        var buffer = [UInt8](repeating: 0, count: chunkSize)

        let success: Bool = input.withUnsafeBytes { rawPtr in
            guard let base = rawPtr.bindMemory(to: Bytef.self).baseAddress else { return false }
            stream.next_in = UnsafeMutablePointer(mutating: base)
            stream.avail_in = uInt(input.count)

            repeat {
                let produced: Int = buffer.withUnsafeMutableBytes { outPtr in
                    stream.next_out = outPtr.bindMemory(to: Bytef.self).baseAddress
                    stream.avail_out = uInt(chunkSize)
                    status = inflate(&stream, Z_NO_FLUSH)
                    return chunkSize - Int(stream.avail_out)
                }
                if produced > 0 {
                    output.append(buffer, count: produced)
                }
            } while status == Z_OK

            return status == Z_STREAM_END
        }
        return success ? output : nil
    }
}
#endif
