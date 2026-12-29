// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
import WebKit
#if canImport(UIKit)
import UIKit
#endif
import ArkCore

/// Phase-1 ARK Studio WebView workspace authenticated via HttpOnly `ark_mobile` cookie.
///
/// Security model (mirrors Android `WebActivity`):
/// - For Quick Tunnel (`*.trycloudflare.com`) servers, verifies P-256 identity via
///   `GET /api/mobile/identity?nonce=…` BEFORE injecting `ark_mobile` or loading the URL.
/// - Preserves WKWebView's default Mobile Safari UA and appends `ARKStudioiOS/<version>`.
/// - Injects `ark_mobile` (HttpOnly, SameSite=Lax, Secure on HTTPS) and `ark_device`
///   into `WKHTTPCookieStore` so page scripts never read the raw device token.
/// - Enforces `LinkPolicy` for navigation, `target="_blank"`, and `window.open()`.
/// - Handles JS alert/confirm/prompt dialogs, file downloads (via share sheet),
///   Cloudflare tunnel outage detection, `/login` recovery, pull-to-refresh, and theme sync.
public struct WebWorkspaceView: View {
    public let server: SavedServer
    public let session: AccountSession
    public let deviceId: String
    public let onExitToServers: () -> Void
    public let onSessionExpired: () -> Void
    public let onRelinkRequested: (() -> Void)?
    public let onIdentityPinned: ((ServerIdentity) -> Void)?

    @StateObject private var controller = WebViewController()

    public init(
        server: SavedServer,
        session: AccountSession,
        deviceId: String,
        onExitToServers: @escaping () -> Void,
        onSessionExpired: @escaping () -> Void,
        onRelinkRequested: (() -> Void)? = nil,
        onIdentityPinned: ((ServerIdentity) -> Void)? = nil
    ) {
        self.server = server
        self.session = session
        self.deviceId = deviceId
        self.onExitToServers = onExitToServers
        self.onSessionExpired = onSessionExpired
        self.onRelinkRequested = onRelinkRequested
        self.onIdentityPinned = onIdentityPinned
    }

    public var body: some View {
        NavigationStack {
            ZStack(alignment: .top) {
                #if os(iOS)
                ArkWebViewRepresentable(
                    server: server,
                    session: session,
                    deviceId: deviceId,
                    controller: controller,
                    onSessionExpired: onSessionExpired,
                    onIdentityPinned: onIdentityPinned
                )
                .ignoresSafeArea(edges: .bottom)
                #endif

                if let error = controller.loadError {
                    errorRecoveryView(error)
                } else if controller.isVerifyingTunnel {
                    VStack(spacing: 12) {
                        ProgressView()
                        Text(NSLocalizedString("web_verifying_tunnel", comment: ""))
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(.background)
                } else if controller.isLoading {
                    ProgressView(value: controller.estimatedProgress)
                        .progressViewStyle(.linear)
                }
            }
            .navigationTitle(server.name)
            .navigationBarTitleDisplayMode(.inline)
            .toolbarBackground(controller.chromeColor != nil ? .visible : .automatic, for: .navigationBar)
            .toolbarBackground(controller.chromeColor ?? Color.clear, for: .navigationBar)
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
                    .disabled(!controller.canGoBack || controller.loadError != nil)

                    Button {
                        controller.reload()
                    } label: {
                        Image(systemName: "arrow.clockwise")
                    }
                }
            }
            .alert(
                NSLocalizedString("web_notice_title", comment: ""),
                isPresented: Binding(
                    get: { controller.alertMessage != nil },
                    set: { if !$0 { controller.alertMessage = nil } }
                )
            ) {
                Button(NSLocalizedString("action_ok", comment: ""), role: .cancel) {}
            } message: {
                Text(controller.alertMessage ?? "")
            }
        }
        .preferredColorScheme(controller.chromeScheme)
    }

    private func errorRecoveryView(_ error: WebLoadError) -> some View {
        VStack(spacing: 16) {
            Image(systemName: error.isIdentityFailure ? "shield.slash" : "wifi.exclamationmark")
                .font(.system(size: 44))
                .foregroundStyle(error.isIdentityFailure ? .red : .orange)
            Text(error.title)
                .font(.headline)
                .multilineTextAlignment(.center)
            Text(error.message)
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
            HStack(spacing: 12) {
                Button {
                    controller.retry()
                } label: {
                    Label(NSLocalizedString("action_retry", comment: ""), systemImage: "arrow.clockwise")
                }
                .buttonStyle(.borderedProminent)

                if (server.isQuickTunnel || server.identity != nil), let onRelinkRequested {
                    Button {
                        onRelinkRequested()
                    } label: {
                        Label(NSLocalizedString("action_relink", comment: ""), systemImage: "link")
                    }
                    .buttonStyle(.bordered)
                }
            }
            Button(NSLocalizedString("action_servers", comment: "")) {
                onExitToServers()
            }
            .buttonStyle(.plain)
            .font(.footnote)
            .padding(.top, 4)
        }
        .padding(24)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(.background)
    }
}

private struct WebLoadError: Equatable {
    let title: String
    let message: String
    let isIdentityFailure: Bool
}

@MainActor
private final class WebViewController: ObservableObject {
    @Published var isLoading = true
    @Published var isVerifyingTunnel = false
    @Published var estimatedProgress: Double = 0
    @Published var canGoBack = false
    @Published var loadError: WebLoadError?
    @Published var alertMessage: String?
    @Published var chromeColor: Color?
    @Published var chromeScheme: ColorScheme?

    weak var webView: WKWebView?
    var onStartLoad: (() -> Void)?

    func goBack() {
        webView?.goBack()
    }

    func reload() {
        if loadError != nil || webView?.url == nil {
            onStartLoad?()
        } else {
            webView?.reload()
        }
    }

    func retry() {
        onStartLoad?()
    }
}

#if os(iOS)
@MainActor
private final class WeakScriptMessageHandler: NSObject, WKScriptMessageHandler {
    weak var target: (any WKScriptMessageHandler)?

    init(target: any WKScriptMessageHandler) {
        self.target = target
    }

    func userContentController(
        _ userContentController: WKUserContentController,
        didReceive message: WKScriptMessage
    ) {
        target?.userContentController(userContentController, didReceive: message)
    }
}

private struct ArkWebViewRepresentable: UIViewRepresentable {
    let server: SavedServer
    let session: AccountSession
    let deviceId: String
    let controller: WebViewController
    let onSessionExpired: () -> Void
    let onIdentityPinned: ((ServerIdentity) -> Void)?

    func makeCoordinator() -> Coordinator {
        Coordinator(
            server: server,
            session: session,
            deviceId: deviceId,
            controller: controller,
            onSessionExpired: onSessionExpired,
            onIdentityPinned: onIdentityPinned
        )
    }

    func makeUIView(context: Context) -> WKWebView {
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .default()
        configuration.allowsInlineMediaPlayback = true

        let contentController = configuration.userContentController
        contentController.add(
            WeakScriptMessageHandler(target: context.coordinator),
            name: Coordinator.themeHandlerName
        )
        contentController.addUserScript(
            WKUserScript(
                source: Coordinator.themeBridgeScript,
                injectionTime: .atDocumentEnd,
                forMainFrameOnly: true
            )
        )

        let webView = WKWebView(frame: .zero, configuration: configuration)
        #if DEBUG
        if #available(iOS 16.4, *) {
            webView.isInspectable = true
        }
        #endif
        webView.navigationDelegate = context.coordinator
        webView.uiDelegate = context.coordinator
        webView.allowsBackForwardNavigationGestures = true

        let refreshControl = UIRefreshControl()
        refreshControl.addTarget(
            context.coordinator,
            action: #selector(Coordinator.handleRefresh(_:)),
            for: .valueChanged
        )
        webView.scrollView.refreshControl = refreshControl

        controller.webView = webView
        controller.onStartLoad = { [weak coordinator = context.coordinator, weak webView] in
            guard let webView else { return }
            coordinator?.beginLoad(in: webView)
        }
        context.coordinator.refreshControl = refreshControl
        context.coordinator.observe(webView)
        context.coordinator.beginLoad(in: webView)
        return webView
    }

    func updateUIView(_ uiView: WKWebView, context: Context) {}

    static func dismantleUIView(_ uiView: WKWebView, coordinator: Coordinator) {
        coordinator.cleanup(uiView)
    }

    @MainActor
    final class Coordinator: NSObject, WKNavigationDelegate, WKUIDelegate, WKDownloadDelegate, WKScriptMessageHandler {
        static let themeHandlerName = "ARKiOSTheme"

        static let themeProbeJS = """
        (function(){try{
          var h=window.webkit&&window.webkit.messageHandlers&&window.webkit.messageHandlers.ARKiOSTheme;
          if(!h)return;
          var d=document.documentElement;
          var c=getComputedStyle(d).getPropertyValue('--bg').trim();
          if(!c){var m=document.querySelector('meta[name="theme-color"]');c=m?m.content:'';}
          if(!c&&document.body){c=getComputedStyle(document.body).backgroundColor;}
          h.postMessage({theme:d.dataset.theme||'',background:c||''});
        }catch(e){}})()
        """

        static let themeBridgeScript = """
        (function(){
          if(window.__arkIOSThemeHooked)return;
          window.__arkIOSThemeHooked=true;
          function report(){ \(themeProbeJS); }
          window.addEventListener('ark:theme-applied',report);
          report();
        })();
        """

        static let cloudflareProbeJS = """
        (function(){
          return document.getElementById('cf-error-details')
            && document.getElementById('cf-wrapper')
            && /cloudflare/i.test(document.title||'')
            ? 'cloudflare-down' : '';
        })()
        """

        let server: SavedServer
        let session: AccountSession
        let deviceId: String
        let controller: WebViewController
        let onSessionExpired: () -> Void
        let onIdentityPinned: ((ServerIdentity) -> Void)?

        weak var refreshControl: UIRefreshControl?
        private var observations: [NSKeyValueObservation] = []
        private var loadTask: Task<Void, Never>?
        private var userAgentConfigured = false
        private var checkingLogin = false
        private var downloadDestinations: [ObjectIdentifier: URL] = [:]

        init(
            server: SavedServer,
            session: AccountSession,
            deviceId: String,
            controller: WebViewController,
            onSessionExpired: @escaping () -> Void,
            onIdentityPinned: ((ServerIdentity) -> Void)?
        ) {
            self.server = server
            self.session = session
            self.deviceId = deviceId
            self.controller = controller
            self.onSessionExpired = onSessionExpired
            self.onIdentityPinned = onIdentityPinned
        }

        func cleanup(_ webView: WKWebView) {
            loadTask?.cancel()
            loadTask = nil
            observations.removeAll()
            refreshControl?.endRefreshing()
            webView.configuration.userContentController.removeScriptMessageHandler(forName: Self.themeHandlerName)
            webView.stopLoading()
            webView.navigationDelegate = nil
            webView.uiDelegate = nil
            controller.onStartLoad = nil
        }

        func observe(_ webView: WKWebView) {
            observations = [
                webView.observe(\.isLoading, options: [.new]) { [weak self] _, change in
                    guard let value = change.newValue else { return }
                    Task { @MainActor [weak self] in
                        self?.controller.isLoading = value
                    }
                },
                webView.observe(\.estimatedProgress, options: [.new]) { [weak self] _, change in
                    guard let value = change.newValue else { return }
                    Task { @MainActor [weak self] in
                        self?.controller.estimatedProgress = value
                    }
                },
                webView.observe(\.canGoBack, options: [.new]) { [weak self] _, change in
                    guard let value = change.newValue else { return }
                    Task { @MainActor [weak self] in
                        self?.controller.canGoBack = value
                    }
                },
            ]
        }

        @objc func handleRefresh(_ sender: UIRefreshControl) {
            controller.reload()
        }

        func beginLoad(in webView: WKWebView) {
            loadTask?.cancel()
            controller.loadError = nil
            controller.isLoading = true

            loadTask = Task { @MainActor [weak self, weak webView] in
                guard let self, let webView else { return }
                if self.server.isQuickTunnel {
                    self.controller.isVerifyingTunnel = true
                    let ok = await self.verifyTunnelIdentity()
                    self.controller.isVerifyingTunnel = false
                    guard !Task.isCancelled else { return }
                    if !ok {
                        self.controller.isLoading = false
                        self.refreshControl?.endRefreshing()
                        return
                    }
                }
                guard !Task.isCancelled else { return }
                if !self.userAgentConfigured {
                    let defaultUA = await self.evalString(webView, "navigator.userAgent")
                    guard !Task.isCancelled else { return }
                    webView.customUserAgent = ArkApiClient.appendUserAgent(defaultUA ?? "")
                    self.userAgentConfigured = true
                }
                await self.injectCookies(into: webView)
                guard !Task.isCancelled, let url = URL(string: self.server.serverUrl) else { return }
                webView.load(URLRequest(url: url))
            }
        }

        private func verifyTunnelIdentity() async -> Bool {
            let nonce = ServerIdentity.newNonce()
            let client = ArkApiClient(baseUrl: server.serverUrl)
            do {
                let answer = try await client.identity(nonce: nonce)
                let check = ServerIdentity.check(
                    baseUrl: server.serverUrl,
                    nonce: nonce,
                    answer: answer,
                    storedId: server.identity?.serverId,
                    storedKey: server.identity?.publicKey
                )
                guard check.ok, let verified = check.identity else {
                    controller.loadError = WebLoadError(
                        title: NSLocalizedString("web_identity_failed_title", comment: ""),
                        message: String(
                            format: NSLocalizedString("error_identity_check_failed", comment: ""),
                            check.problem.rawValue
                        ),
                        isIdentityFailure: true
                    )
                    return false
                }
                if server.identity == nil {
                    onIdentityPinned?(verified)
                }
                return true
            } catch let apiError as ApiError {
                controller.loadError = WebLoadError(
                    title: NSLocalizedString("web_tunnel_unreachable_title", comment: ""),
                    message: apiError.isUnreachable
                        ? String(format: NSLocalizedString("error_tunnel_unreachable", comment: ""), server.displayHost)
                        : apiError.message,
                    isIdentityFailure: false
                )
                return false
            } catch {
                controller.loadError = WebLoadError(
                    title: NSLocalizedString("web_tunnel_unreachable_title", comment: ""),
                    message: error.localizedDescription,
                    isIdentityFailure: false
                )
                return false
            }
        }

        private func injectCookies(into webView: WKWebView) async {
            let cookieStore = webView.configuration.websiteDataStore.httpCookieStore
            let cookies = ArkApiClient.webCookies(for: session, deviceId: deviceId)
            for cookie in cookies {
                await withCheckedContinuation { (continuation: CheckedContinuation<Void, Never>) in
                    cookieStore.setCookie(cookie) {
                        continuation.resume()
                    }
                }
            }
        }

        private func evalString(_ webView: WKWebView, _ script: String) async -> String? {
            await withCheckedContinuation { continuation in
                webView.evaluateJavaScript(script) { result, _ in
                    continuation.resume(returning: result as? String)
                }
            }
        }

        private func handleLinkAction(
            _ url: URL,
            mainFrame: Bool,
            webView: WKWebView,
            loadStayInWebView: Bool = false
        ) -> Bool {
            let action = LinkPolicy.decide(
                url.absoluteString,
                mainFrame: mainFrame,
                in: [server.serverUrl, webView.url?.absoluteString]
            )
            switch action {
            case .stay:
                if loadStayInWebView {
                    webView.load(URLRequest(url: url))
                }
                return true
            case .browser, .mail:
                UIApplication.shared.open(url)
                return false
            case .file:
                let path = LinkPolicy.filePath(url.absoluteString)
                controller.alertMessage = String(format: NSLocalizedString("web_file_link_message", comment: ""), path)
                return false
            case .block:
                return false
            }
        }

        private func checkLogin(in webView: WKWebView) async {
            guard !checkingLogin else { return }
            checkingLogin = true
            defer { checkingLogin = false }
            let client = ArkApiClient(
                baseUrl: server.serverUrl,
                token: session.token,
                deviceId: deviceId
            )
            do {
                let status = try await client.sessionStatus()
                if status.authenticated {
                    await injectCookies(into: webView)
                    if let url = URL(string: server.serverUrl) {
                        webView.load(URLRequest(url: url))
                    }
                } else {
                    onSessionExpired()
                }
            } catch let apiError as ApiError {
                if apiError.isSignedOut {
                    onSessionExpired()
                }
            } catch {
                // Keep session intact on transient network failure.
            }
        }

        private func recordLoadFailure(_ error: Error) {
            refreshControl?.endRefreshing()
            let nsError = error as NSError
            if nsError.code == NSURLErrorCancelled
                || (nsError.domain == "WebKitErrorDomain" && nsError.code == 102) {
                return
            }
            let isTlsError = nsError.domain == NSURLErrorDomain
                && nsError.code <= NSURLErrorSecureConnectionFailed
                && nsError.code >= NSURLErrorClientCertificateRequired
            let message = isTlsError
                ? NSLocalizedString("error_tls_failed", comment: "")
                : nsError.localizedDescription
            controller.loadError = WebLoadError(
                title: NSLocalizedString(
                    server.isQuickTunnel ? "web_tunnel_unreachable_title" : "error_title",
                    comment: ""
                ),
                message: message,
                isIdentityFailure: isTlsError
            )
        }

        // MARK: - WKNavigationDelegate

        func webView(
            _ webView: WKWebView,
            decidePolicyFor navigationAction: WKNavigationAction
        ) async -> WKNavigationActionPolicy {
            guard let url = navigationAction.request.url else {
                return .cancel
            }
            let isMainFrame = navigationAction.targetFrame?.isMainFrame ?? true
            guard handleLinkAction(url, mainFrame: isMainFrame, webView: webView) else {
                return .cancel
            }
            if navigationAction.shouldPerformDownload {
                return .download
            }
            return .allow
        }

        func webView(
            _ webView: WKWebView,
            decidePolicyFor navigationResponse: WKNavigationResponse
        ) async -> WKNavigationResponsePolicy {
            if navigationResponse.isForMainFrame,
               let http = navigationResponse.response as? HTTPURLResponse {
                if http.statusCode == 401 {
                    Task { @MainActor [weak self, weak webView] in
                        guard let self, let webView else { return }
                        await self.checkLogin(in: webView)
                    }
                    return .cancel
                }
                if ArkApiClient.cloudflareDown(
                    status: http.statusCode,
                    serverHeader: http.value(forHTTPHeaderField: "Server"),
                    body: nil
                ) {
                    refreshControl?.endRefreshing()
                    controller.loadError = WebLoadError(
                        title: NSLocalizedString("web_tunnel_unreachable_title", comment: ""),
                        message: String(format: NSLocalizedString("error_tunnel_unreachable", comment: ""), server.displayHost),
                        isIdentityFailure: false
                    )
                    return .cancel
                }
            }
            let disposition = (navigationResponse.response as? HTTPURLResponse)?
                .value(forHTTPHeaderField: "Content-Disposition")?
                .lowercased() ?? ""
            if !navigationResponse.canShowMIMEType || disposition.contains("attachment") {
                return .download
            }
            return .allow
        }

        func webView(
            _ webView: WKWebView,
            navigationAction: WKNavigationAction,
            didBecome download: WKDownload
        ) {
            download.delegate = self
        }

        func webView(
            _ webView: WKWebView,
            navigationResponse: WKNavigationResponse,
            didBecome download: WKDownload
        ) {
            download.delegate = self
        }

        func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
            refreshControl?.endRefreshing()
            Task { @MainActor [weak self, weak webView] in
                guard let self, let webView else { return }
                let cfProbe = await self.evalString(webView, Self.cloudflareProbeJS)
                if cfProbe == "cloudflare-down" {
                    self.controller.loadError = WebLoadError(
                        title: NSLocalizedString("web_tunnel_unreachable_title", comment: ""),
                        message: String(format: NSLocalizedString("error_tunnel_unreachable", comment: ""), self.server.displayHost),
                        isIdentityFailure: false
                    )
                    return
                }
                _ = await self.evalString(webView, Self.themeProbeJS)
                if webView.url?.path.contains("/login") == true {
                    await self.checkLogin(in: webView)
                }
            }
        }

        func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
            recordLoadFailure(error)
        }

        func webView(
            _ webView: WKWebView,
            didFailProvisionalNavigation navigation: WKNavigation!,
            withError error: Error
        ) {
            recordLoadFailure(error)
        }

        func webView(
            _ webView: WKWebView,
            respondTo challenge: URLAuthenticationChallenge
        ) async -> (URLSession.AuthChallengeDisposition, URLCredential?) {
            (.performDefaultHandling, nil)
        }

        // MARK: - WKUIDelegate

        func webView(
            _ webView: WKWebView,
            createWebViewWith configuration: WKWebViewConfiguration,
            for navigationAction: WKNavigationAction,
            windowFeatures: WKWindowFeatures
        ) -> WKWebView? {
            if let url = navigationAction.request.url {
                _ = handleLinkAction(url, mainFrame: true, webView: webView, loadStayInWebView: true)
            }
            return nil
        }

        func webView(
            _ webView: WKWebView,
            runJavaScriptAlertPanelWithMessage message: String,
            initiatedByFrame frame: WKFrameInfo
        ) async {
            guard let presenter = Self.topViewController(from: webView) else { return }
            await withCheckedContinuation { (continuation: CheckedContinuation<Void, Never>) in
                let alert = UIAlertController(title: nil, message: message, preferredStyle: .alert)
                alert.addAction(UIAlertAction(title: NSLocalizedString("action_ok", comment: ""), style: .default) { _ in
                    continuation.resume()
                })
                presenter.present(alert, animated: true)
            }
        }

        func webView(
            _ webView: WKWebView,
            runJavaScriptConfirmPanelWithMessage message: String,
            initiatedByFrame frame: WKFrameInfo
        ) async -> Bool {
            guard let presenter = Self.topViewController(from: webView) else { return false }
            return await withCheckedContinuation { continuation in
                let alert = UIAlertController(title: nil, message: message, preferredStyle: .alert)
                alert.addAction(UIAlertAction(title: NSLocalizedString("action_cancel", comment: ""), style: .cancel) { _ in
                    continuation.resume(returning: false)
                })
                alert.addAction(UIAlertAction(title: NSLocalizedString("action_ok", comment: ""), style: .default) { _ in
                    continuation.resume(returning: true)
                })
                presenter.present(alert, animated: true)
            }
        }

        func webView(
            _ webView: WKWebView,
            runJavaScriptTextInputPanelWithPrompt prompt: String,
            defaultText: String?,
            initiatedByFrame frame: WKFrameInfo
        ) async -> String? {
            guard let presenter = Self.topViewController(from: webView) else { return nil }
            return await withCheckedContinuation { continuation in
                let alert = UIAlertController(title: nil, message: prompt, preferredStyle: .alert)
                alert.addTextField { field in
                    field.text = defaultText
                }
                alert.addAction(UIAlertAction(title: NSLocalizedString("action_cancel", comment: ""), style: .cancel) { _ in
                    continuation.resume(returning: nil)
                })
                alert.addAction(UIAlertAction(title: NSLocalizedString("action_ok", comment: ""), style: .default) { _ in
                    continuation.resume(returning: alert.textFields?.first?.text ?? "")
                })
                presenter.present(alert, animated: true)
            }
        }

        // MARK: - WKDownloadDelegate

        func download(
            _ download: WKDownload,
            decideDestinationUsing response: URLResponse,
            suggestedFilename: String
        ) async -> URL? {
            let safeName = Self.sanitizeFilename(suggestedFilename)
            let dir = FileManager.default.temporaryDirectory
                .appendingPathComponent("ark-downloads/\(UUID().uuidString)", isDirectory: true)
            do {
                try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            } catch {
                return nil
            }
            let target = dir.appendingPathComponent(safeName)
            downloadDestinations[ObjectIdentifier(download)] = target
            return target
        }

        func downloadDidFinish(_ download: WKDownload) {
            guard let fileUrl = downloadDestinations.removeValue(forKey: ObjectIdentifier(download)),
                  let webView = controller.webView,
                  let presenter = Self.topViewController(from: webView) else {
                return
            }
            let activity = UIActivityViewController(activityItems: [fileUrl], applicationActivities: nil)
            if let popover = activity.popoverPresentationController {
                popover.sourceView = presenter.view
                popover.sourceRect = CGRect(
                    x: presenter.view.bounds.midX,
                    y: presenter.view.bounds.midY,
                    width: 0,
                    height: 0
                )
                popover.permittedArrowDirections = []
            }
            let parentDir = fileUrl.deletingLastPathComponent()
            activity.completionWithItemsHandler = { _, _, _, _ in
                try? FileManager.default.removeItem(at: parentDir)
            }
            presenter.present(activity, animated: true)
        }

        func download(_ download: WKDownload, didFailWithError error: Error, resumeData: Data?) {
            if let fileUrl = downloadDestinations.removeValue(forKey: ObjectIdentifier(download)) {
                try? FileManager.default.removeItem(at: fileUrl.deletingLastPathComponent())
            }
            controller.alertMessage = String(
                format: NSLocalizedString("web_download_failed", comment: ""),
                error.localizedDescription
            )
        }

        // MARK: - WKScriptMessageHandler

        func userContentController(
            _ userContentController: WKUserContentController,
            didReceive message: WKScriptMessage
        ) {
            guard message.name == Self.themeHandlerName,
                  message.frameInfo.isMainFrame,
                  Self.isSameOrigin(securityOrigin: message.frameInfo.securityOrigin, serverUrl: server.serverUrl),
                  let body = message.body as? [String: Any] else {
                return
            }
            let theme = body["theme"] as? String
            let background = body["background"] as? String
            guard let parsed = Self.parseWebTheme(theme: theme, background: background) else { return }
            controller.chromeColor = Color(uiColor: parsed.color)
            controller.chromeScheme = parsed.scheme
            controller.webView?.backgroundColor = parsed.color
        }

        // MARK: - Helpers

        private static func sanitizeFilename(_ raw: String) -> String {
            let trimmed = (raw as NSString).lastPathComponent.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed.isEmpty || trimmed == "." || trimmed == ".." {
                return "download"
            }
            return trimmed
        }

        private static func isSameOrigin(securityOrigin: WKSecurityOrigin, serverUrl: String) -> Bool {
            guard let expected = URLComponents(string: serverUrl),
                  let expectedScheme = expected.scheme?.lowercased(),
                  expectedScheme == "http" || expectedScheme == "https" else {
                return false
            }
            let actualScheme = securityOrigin.`protocol`.lowercased()
            guard actualScheme == expectedScheme else { return false }
            let expectedHost = ServerIdentity.hostOf(serverUrl)
            var actualHost = securityOrigin.host.lowercased()
            if actualHost.hasPrefix("[") && actualHost.hasSuffix("]") {
                actualHost = String(actualHost.dropFirst().dropLast())
            }
            guard !expectedHost.isEmpty, actualHost == expectedHost else { return false }
            let expectedPort = expected.port ?? (expectedScheme == "https" ? 443 : 80)
            let actualPort = securityOrigin.port == 0 ? (actualScheme == "https" ? 443 : 80) : securityOrigin.port
            return actualPort == expectedPort
        }

        private static func parseWebTheme(theme: String?, background: String?) -> (color: UIColor, scheme: ColorScheme)? {
            let parsedColor = parseCssColor(background)
            let mode = (theme ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            let knownMode = mode == "dark" || mode == "light"
            guard parsedColor != nil || knownMode else { return nil }
            let isDark: Bool
            if knownMode {
                isDark = mode == "dark"
            } else if let c = parsedColor {
                var r: CGFloat = 0
                var g: CGFloat = 0
                var b: CGFloat = 0
                var a: CGFloat = 0
                c.getRed(&r, green: &g, blue: &b, alpha: &a)
                isDark = (0.2126 * r + 0.7152 * g + 0.0722 * b) < 0.5
            } else {
                isDark = false
            }
            let color = parsedColor ?? (isDark
                ? UIColor(red: 15.0 / 255.0, green: 20.0 / 255.0, blue: 28.0 / 255.0, alpha: 1.0)
                : UIColor(red: 245.0 / 255.0, green: 246.0 / 255.0, blue: 248.0 / 255.0, alpha: 1.0))
            return (color, isDark ? .dark : .light)
        }

        private static func parseCssColor(_ css: String?) -> UIColor? {
            guard let raw = css?.trimmingCharacters(in: .whitespacesAndNewlines), !raw.isEmpty else {
                return nil
            }
            if raw.hasPrefix("#") {
                var hex = String(raw.dropFirst())
                if hex.count == 3 {
                    hex = hex.map { "\($0)\($0)" }.joined()
                }
                guard hex.count == 6 || hex.count == 8,
                      let value = UInt64(String(hex.prefix(6)), radix: 16) else {
                    return nil
                }
                let r = CGFloat((value >> 16) & 0xFF) / 255.0
                let g = CGFloat((value >> 8) & 0xFF) / 255.0
                let b = CGFloat(value & 0xFF) / 255.0
                return UIColor(red: r, green: g, blue: b, alpha: 1.0)
            }
            let lower = raw.lowercased()
            guard (lower.hasPrefix("rgb(") || lower.hasPrefix("rgba(")), lower.hasSuffix(")") else {
                return nil
            }
            let start = lower.index(after: lower.firstIndex(of: "(")!)
            let inner = lower[start..<lower.index(before: lower.endIndex)]
            let parts = inner
                .replacingOccurrences(of: ",", with: " ")
                .replacingOccurrences(of: "/", with: " ")
                .split(whereSeparator: { $0.isWhitespace })
            guard parts.count >= 3,
                  let r = Double(parts[0]), let g = Double(parts[1]), let b = Double(parts[2]),
                  r >= 0, r <= 255, g >= 0, g <= 255, b >= 0, b <= 255 else {
                return nil
            }
            if parts.count >= 4 {
                let alphaStr = parts[3].replacingOccurrences(of: "%", with: "")
                if let alpha = Double(alphaStr), alpha == 0 {
                    return nil
                }
            }
            return UIColor(red: CGFloat(r / 255.0), green: CGFloat(g / 255.0), blue: CGFloat(b / 255.0), alpha: 1.0)
        }

        private static func topViewController(from view: UIView) -> UIViewController? {
            var responder: UIResponder? = view
            while let current = responder {
                if let vc = current as? UIViewController {
                    var top = vc
                    while let presented = top.presentedViewController {
                        top = presented
                    }
                    return top
                }
                responder = current.next
            }
            let scene = UIApplication.shared.connectedScenes
                .compactMap { $0 as? UIWindowScene }
                .first { $0.activationState == .foregroundActive }
            guard var top = scene?.windows.first(where: { $0.isKeyWindow })?.rootViewController else {
                return nil
            }
            while let presented = top.presentedViewController {
                top = presented
            }
            return top
        }
    }
}
#endif
