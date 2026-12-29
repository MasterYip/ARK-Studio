// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import XCTest
@testable import ArkCore

final class LinkPolicyTests: XCTestCase {
    private let server = "https://ark.example.com/"
    private let page = "https://ark.example.com/#/tasks"

    func testArkPagesStayInWebView() {
        XCTAssertEqual(LinkPolicy.decide("https://ark.example.com/#/join/abc", mainFrame: true, arkPages: server, page), .stay)
        XCTAssertEqual(LinkPolicy.decide("https://ARK.example.com:443/api/media/3/raw", mainFrame: true, arkPages: server), .stay)
        XCTAssertEqual(LinkPolicy.decide("http://192.168.1.20:8891/#/home", mainFrame: true, arkPages: "http://192.168.1.20:8891"), .stay)
        XCTAssertEqual(LinkPolicy.decide("https://ark.example.com/x", mainFrame: true, arkPages: "http://ark.example.com/", page), .stay)
        XCTAssertEqual(LinkPolicy.decide("http://[::1]:8891/api/health", mainFrame: true, arkPages: "http://[::1]:8891/"), .stay)
    }

    func testOtherSitesOpenInBrowser() {
        XCTAssertEqual(LinkPolicy.decide("https://github.com/MasterYip/ARK-Studio", mainFrame: true, arkPages: server, page), .browser)
        XCTAssertEqual(LinkPolicy.decide("http://ark.example.com/", mainFrame: true, arkPages: server), .browser)
        XCTAssertEqual(LinkPolicy.decide("https://ark.example.com:8443/", mainFrame: true, arkPages: server), .browser)
        XCTAssertEqual(LinkPolicy.decide("https://other-ark.example.org/#/home", mainFrame: true, arkPages: server), .browser)
        XCTAssertEqual(LinkPolicy.decide("https://example.org/", mainFrame: true), .browser)
        XCTAssertEqual(LinkPolicy.decide("https://example.org/", mainFrame: true, arkPages: nil), .browser)
    }

    func testFramesKeepEmbeddedContentAndMainFrameBlocksBlankOrBlob() {
        XCTAssertEqual(LinkPolicy.decide("https://www.youtube.com/embed/x", mainFrame: false, arkPages: server), .stay)
        XCTAssertEqual(LinkPolicy.decide("http://cdn.example.org/frame", mainFrame: false, arkPages: server), .stay)
        XCTAssertEqual(LinkPolicy.decide("about:blank", mainFrame: false, arkPages: server), .stay)
        XCTAssertEqual(LinkPolicy.decide("blob:https://ark.example.com/1234", mainFrame: false, arkPages: server), .stay)
        XCTAssertEqual(LinkPolicy.decide("about:blank", mainFrame: true, arkPages: server), .block)
        XCTAssertEqual(LinkPolicy.decide("blob:https://ark.example.com/1234", mainFrame: true, arkPages: server), .block)
        XCTAssertEqual(LinkPolicy.decide("javascript:alert(1)", mainFrame: false, arkPages: server), .block)
        XCTAssertEqual(LinkPolicy.decide("data:text/html,<b>x</b>", mainFrame: false, arkPages: server), .block)
    }

    func testOnlyKnownSchemesLeave() {
        XCTAssertEqual(LinkPolicy.decide("mailto:a@example.com", mainFrame: true, arkPages: server), .mail)
        XCTAssertEqual(LinkPolicy.decide("MAILTO:a@example.com", mainFrame: true, arkPages: server), .mail)
        XCTAssertEqual(LinkPolicy.decide("file:///E:/tasks/20261120_X", mainFrame: true, arkPages: server), .file)
        XCTAssertEqual(LinkPolicy.decide("javascript:alert(1)", mainFrame: true, arkPages: server), .block)
        XCTAssertEqual(LinkPolicy.decide(" JavaScript:alert(1)", mainFrame: true, arkPages: server), .block)
        XCTAssertEqual(LinkPolicy.decide("data:text/html,<b>x</b>", mainFrame: true, arkPages: server), .block)
        XCTAssertEqual(LinkPolicy.decide("intent://scan/#Intent;scheme=zxing;package=x.y;end", mainFrame: true, arkPages: server), .block)
        XCTAssertEqual(LinkPolicy.decide("vscode://file/E:/x", mainFrame: true, arkPages: server), .block)
        XCTAssertEqual(LinkPolicy.decide("tel:123", mainFrame: true, arkPages: server), .block)
        XCTAssertEqual(LinkPolicy.decide("", mainFrame: true, arkPages: server), .block)
        XCTAssertEqual(LinkPolicy.decide(nil, mainFrame: true, arkPages: server), .block)
        XCTAssertEqual(LinkPolicy.decide("https://", mainFrame: true, arkPages: server), .block)
    }

    func testFilePathsAndOrigins() {
        XCTAssertEqual(LinkPolicy.filePath("file:///E:/tasks/20261120_X"), "E:/tasks/20261120_X")
        XCTAssertEqual(LinkPolicy.filePath("file:///home/u/a%20b"), "/home/u/a b")
        XCTAssertEqual(LinkPolicy.filePath(nil), "")
        XCTAssertEqual(LinkPolicy.origin("HTTPS://Ark.Example.com:443/x?y#z"), "https://ark.example.com")
        XCTAssertEqual(LinkPolicy.origin("http://h:8891/"), "http://h:8891")
        XCTAssertEqual(LinkPolicy.origin("mailto:a@b"), "")
        XCTAssertEqual(LinkPolicy.origin("not a url"), "")
    }
}
