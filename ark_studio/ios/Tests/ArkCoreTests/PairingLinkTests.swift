// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import XCTest
@testable import ArkCore

final class PairingLinkTests: XCTestCase {
    func testRelinkAndPairingQrLinks() {
        let relink = PairingLink.parse(
            "https://new-words-here-now.trycloudflare.com/#relink=0123456789ABCDEFabcd"
        )
        XCTAssertNotNil(relink)
        XCTAssertEqual(relink?.baseUrl, "https://new-words-here-now.trycloudflare.com/")
        XCTAssertEqual(relink?.isRelink, true)
        XCTAssertEqual(relink?.relinkId, "0123456789abcdefabcd")
        XCTAssertEqual(relink?.hasCode, false)

        let pair = PairingLink.parse("https://a-b-c-d.trycloudflare.com/#pair=arkp_x1")
        XCTAssertEqual(pair?.isRelink, false)
        XCTAssertEqual(pair?.code, "arkp_x1")

        // Non-20-hex relink IDs are ignored.
        XCTAssertEqual(PairingLink.parse("https://x.example/#relink=abc")?.isRelink, false)
        XCTAssertEqual(PairingLink.parse("https://x.example/#relink=0123456789abcdefabcd0")?.isRelink, false)
    }

    func testShortCodeAndChineseFullWidthRelinkInput() {
        XCTAssertEqual(
            PairingLink.shortCodeUrl(" Able-Baker-Charlie-Delta "),
            "https://able-baker-charlie-delta.trycloudflare.com/"
        )
        XCTAssertNil(PairingLink.shortCodeUrl("hello"))
        XCTAssertNil(PairingLink.shortCodeUrl("bad code-x"))
        XCTAssertNil(PairingLink.shortCodeUrl("https://a-b.trycloudflare.com/"))

        XCTAssertEqual(
            PairingLink.parseRelinkInput("able-baker-charlie-delta")?.baseUrl,
            "https://able-baker-charlie-delta.trycloudflare.com/"
        )
        XCTAssertEqual(
            PairingLink.parseRelinkInput("able-baker-charlie-delta.trycloudflare.com")?.baseUrl,
            "https://able-baker-charlie-delta.trycloudflare.com/"
        )
        XCTAssertEqual(
            PairingLink.parseRelinkInput("https://w-x-y-z.trycloudflare.com/#pair=arkp_1")?.hasCode,
            false
        )
        XCTAssertEqual(
            PairingLink.parseRelinkInput("192。168。1。5：8890")?.baseUrl,
            "http://192.168.1.5:8890/"
        )
        XCTAssertEqual(
            PairingLink.parseRelinkInput("ａｂｌｅ－baker－charlie－delta")?.baseUrl,
            "https://able-baker-charlie-delta.trycloudflare.com/"
        )
        XCTAssertNil(PairingLink.parseRelinkInput("hello"))

        XCTAssertTrue(PairingLink.isQuickTunnel("https://a-b-c-d.trycloudflare.com/"))
        XCTAssertFalse(PairingLink.isQuickTunnel("https://trycloudflare.com/"))
        XCTAssertFalse(PairingLink.isQuickTunnel("https://eviltrycloudflare.com/"))
        XCTAssertFalse(PairingLink.isQuickTunnel("http://192.168.1.5/"))
    }

    func testTransportSecurityAndOriginChecks() {
        XCTAssertTrue(PairingLink.isPrivateHost("http://192.168.1.5:8890/"))
        XCTAssertTrue(PairingLink.isPrivateHost("http://10.0.0.2:8890/"))
        XCTAssertTrue(PairingLink.isPrivateHost("http://172.20.1.5:8890/"))
        XCTAssertTrue(PairingLink.isPrivateHost("http://100.64.1.2:8890/"))
        XCTAssertTrue(PairingLink.isPrivateHost("http://localhost:8890/"))
        XCTAssertTrue(PairingLink.isPrivateHost("http://workstation.local:8890/"))
        XCTAssertFalse(PairingLink.isPrivateHost("http://ark.example.com/"))

        XCTAssertTrue(PairingLink.isInsecurePublic("http://ark.example.com/"))
        XCTAssertFalse(PairingLink.isInsecurePublic("https://ark.example.com/"))
        XCTAssertFalse(PairingLink.isInsecurePublic("http://192.168.1.5:8890/"))

        XCTAssertTrue(PairingLink.sameOrigin("https://ark.example.com:443/a", "https://ARK.EXAMPLE.COM/b"))
        XCTAssertFalse(PairingLink.sameOrigin("https://ark.example.com/", "http://ark.example.com/"))
        XCTAssertFalse(PairingLink.sameOrigin("https://ark.example.com/", "https://evil.example.com/"))
    }
}
