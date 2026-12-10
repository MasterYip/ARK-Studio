// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import XCTest
@testable import ArkCore

final class ServerUrlTests: XCTestCase {
    func testNormalizeCanonicalizesSchemeHostAndDefaultPorts() {
        XCTAssertEqual(ServerUrl.normalize("192.168.1.20:8891"), "http://192.168.1.20:8891/")
        XCTAssertEqual(ServerUrl.normalize("HTTP://Example.COM:80/ark/"), "http://example.com/ark/")
        XCTAssertEqual(ServerUrl.normalize("HTTPS://Ark.Example.COM:443"), "https://ark.example.com/")
        XCTAssertEqual(ServerUrl.normalize("https://ark.example.com:8443/app?a=1#pair=xyz"),
                       "https://ark.example.com:8443/app?a=1#pair=xyz")
        XCTAssertEqual(ServerUrl.normalize("[::1]:8891"), "http://[::1]:8891/")
        XCTAssertNil(ServerUrl.normalize(""))
        XCTAssertNil(ServerUrl.normalize("ftp://example.com"))
    }

    func testWithoutFragmentAndIdentityDeduplication() {
        let qr = "https://ark.example.com/studio/?tab=1#pair=arkp_123"
        XCTAssertEqual(ServerUrl.withoutFragment(qr), "https://ark.example.com/studio/?tab=1")
        XCTAssertTrue(ServerUrl.sameServer(
            "https://ARK.EXAMPLE.COM:443/#pair=arkp_1",
            "https://ark.example.com"
        ))
        XCTAssertEqual(ServerUrl.identity("http://192.168.1.5:8890/"), "http://192.168.1.5:8890")
        XCTAssertEqual(ServerUrl.displayHost("http://192.168.1.5:8890/"), "192.168.1.5:8890")
        XCTAssertEqual(ServerUrl.defaultName("http://192.168.1.5:8890/"), "ARK \u{00B7} 192.168.1.5:8890")
    }

    func testExtractFromQrAcceptsPlainEmbeddedAndHostOnlyPayloads() {
        XCTAssertEqual(
            ServerUrl.extractFromQr("{\"url\":\"https:\\/\\/a-b.trycloudflare.com\\/#pair=arkp_9\"}"),
            "https://a-b.trycloudflare.com/#pair=arkp_9"
        )
        XCTAssertEqual(ServerUrl.extractFromQr("192.168.1.10:8890"), "http://192.168.1.10:8890/")
        XCTAssertNil(ServerUrl.extractFromQr("hello"))
        XCTAssertNil(ServerUrl.extractFromQr("   "))
    }
}
