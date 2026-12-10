// swift-tools-version: 5.9
// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import PackageDescription

let package = Package(
    name: "ArkCore",
    defaultLocalization: "en",
    platforms: [
        .iOS(.v16),
        .macOS(.v13),
    ],
    products: [
        .library(
            name: "ArkCore",
            targets: ["ArkCore"]
        ),
    ],
    targets: [
        .target(
            name: "ArkCore",
            path: "Sources/ArkCore"
        ),
        .testTarget(
            name: "ArkCoreTests",
            dependencies: ["ArkCore"],
            path: "Tests/ArkCoreTests"
        ),
    ]
)
