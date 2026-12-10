// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
import WebKit
import ArkCore

/// Phase-1 ARK Studio WebView workspace authenticated via HttpOnly `ark_mobile` cookie.
///
/// Security model (mirrors Android `WebActivity`):
/// - Injects `ark_mobile` (HttpOnly, SameSite=Lax, Secure on HTTPS) and `ark_device`
///   into `WKHTTPCookieStore` before loading the server URL so page scripts never
///   read the raw device token.
/// - Restricts in-app navigation to `PairingLink.sameOrigin(server.serverUrl, url)`.
///   Any external link opens in Safari via `UIApplication.shared.open`.
public struct WebWorkspaceView: View {
    public let server: SavedServer
    public let session: AccountSession
    public let deviceId: String
    public let onExitToServers: () -> Void
    public let onSessionExpired: () -> Void

    @StateObject private var controller = WebViewController()

    public init(
        server: SavedServer,
        session: AccountSession,
        deviceId: String,
        onExitToServers: @escaping () -> Void,
        onSessionExpired: @escaping () -> Void
    ) {
        self.server = server
        self.session = session
        self.deviceId = deviceId
        self.onExitToServers = onExitToServers
        self.onSessionExpired = onSessionExpired
    }

    public var body: some View {
        NavigationStack {
            ZStack(alignment: .top) {
                ArkWebViewRepresentable(
                    serverUrl: server.serverUrl,
                    session: session,
                    deviceId: deviceId,
                    controller: controller,
                    onSessionExpired: onSessionExpired
                )
                .ignoresSafeArea(edges: .bottom)

                if controller.isLoading {
                    ProgressView(value: controller.estimatedProgress)
                        .progressViewStyle(.linear)
                }
            }
            .navigationTitle(server.name)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button {
                        onExitToServers()
                    } label: {
                        Label(NSLocalizedString("action_servers", comment: ""), systemImage: "server.rack")
                    }
                }
                ToolbarItemGroup(placement: .topBarTrailing) {
                    Button {
                        controller.goBack()
                    } label: {
                        Image(systemName: "chevron.backward")
                    }
                    .disabled(!controller.canGoBack)

                    Button {
                        controller.reload()
                    } label: {
                        Image(systemName: "arrow.clockwise")
                    }
                }
            }
        }
    }
}

@MainActor
private final class WebViewController: ObservableObject {
    @Published var isLoading = true
    @Published var estimatedProgress: Double = 0
    @Published var canGoBack = false

    weak var webView: WKWebView?

    func goBack() {
        webView?.goBack()
    }

    func reload() {
        webView?.reload()
    }
}

#if os(iOS)
private struct ArkWebViewRepresentable: UIViewRepresentable {
    let serverUrl: String
    let session: AccountSession
    let deviceId: String
    let controller: WebViewController
    let onSessionExpired: () -> Void

    func makeCoordinator() -> Coordinator {
        Coordinator(
            serverUrl: serverUrl,
            controller: controller,
            onSessionExpired: onSessionExpired
        )
    }

    func makeUIView(context: Context) -> WKWebView {
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .default()
        configuration.allowsInlineMediaPlayback = true

        let webView = WKWebView(frame: .zero, configuration: configuration)
        webView.navigationDelegate = context.coordinator
        webView.allowsBackForwardNavigationGestures = true
        webView.customUserAgent = ArkApiClient.userAgent
        controller.webView = webView
        context.coordinator.observe(webView)

        injectCookiesAndLoad(webView: webView)
        return webView
    }

    func updateUIView(_ uiView: WKWebView, context: Context) {}

    private func injectCookiesAndLoad(webView: WKWebView) {
        let cookieStore = webView.configuration.websiteDataStore.httpCookieStore
        let cookies = ArkApiClient.webCookies(for: session, deviceId: deviceId)
        let group = DispatchGroup()
        for cookie in cookies {
            group.enter()
            cookieStore.setCookie(cookie) {
                group.leave()
            }
        }
        group.notify(queue: .main) {
            if let url = URL(string: serverUrl) {
                webView.load(URLRequest(url: url))
            }
        }
    }

    final class Coordinator: NSObject, WKNavigationDelegate {
        let serverUrl: String
        let controller: WebViewController
        let onSessionExpired: () -> Void
        private var observations: [NSKeyValueObservation] = []

        init(serverUrl: String, controller: WebViewController, onSessionExpired: @escaping () -> Void) {
            self.serverUrl = serverUrl
            self.controller = controller
            self.onSessionExpired = onSessionExpired
        }

        func observe(_ webView: WKWebView) {
            observations = [
                webView.observe(\.isLoading, options: [.new]) { [weak self] view, _ in
                    Task { @MainActor in self?.controller.isLoading = view.isLoading }
                },
                webView.observe(\.estimatedProgress, options: [.new]) { [weak self] view, _ in
                    Task { @MainActor in self?.controller.estimatedProgress = view.estimatedProgress }
                },
                webView.observe(\.canGoBack, options: [.new]) { [weak self] view, _ in
                    Task { @MainActor in self?.controller.canGoBack = view.canGoBack }
                },
            ]
        }

        func webView(
            _ webView: WKWebView,
            decidePolicyFor navigationAction: WKNavigationAction,
            decisionHandler: @escaping (WKNavigationActionPolicy) -> Void
        ) {
            guard let url = navigationAction.request.url else {
                decisionHandler(.cancel)
                return
            }
            if url.scheme == "about" {
                decisionHandler(.allow)
                return
            }
            if PairingLink.sameOrigin(serverUrl, url.absoluteString) {
                decisionHandler(.allow)
                return
            }
            if navigationAction.navigationType == .linkActivated || navigationAction.targetFrame?.isMainFrame == true {
                UIApplication.shared.open(url)
            }
            decisionHandler(.cancel)
        }

        func webView(
            _ webView: WKWebView,
            decidePolicyFor navigationResponse: WKNavigationResponse,
            decisionHandler: @escaping (WKNavigationResponsePolicy) -> Void
        ) {
            if navigationResponse.isForMainFrame,
               let http = navigationResponse.response as? HTTPURLResponse,
               http.statusCode == 401 {
                decisionHandler(.cancel)
                Task { @MainActor in onSessionExpired() }
                return
            }
            decisionHandler(.allow)
        }
    }
}
#endif
