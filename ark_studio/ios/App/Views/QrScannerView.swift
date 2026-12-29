// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
import AVFoundation
#if canImport(UIKit)
import UIKit
#endif

/// On-demand QR scanner using Apple `AVFoundation` (zero third-party camera SDKs).
/// Requests camera permission only when presented, and provides a manual paste
/// fallback for iOS Simulator or users who prefer pasting a pairing link.
public struct QrScannerView: View {
    public let onScanned: (String) -> Void
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL

    @State private var authorizationStatus: AVAuthorizationStatus = AVCaptureDevice.authorizationStatus(for: .video)
    @State private var manualLink = ""
    @State private var showManualEntry = false

    public init(onScanned: @escaping (String) -> Void) {
        self.onScanned = onScanned
    }

    public var body: some View {
        NavigationStack {
            Group {
                if showManualEntry || !cameraAvailable {
                    manualFallbackView
                } else {
                    switch authorizationStatus {
                    case .authorized:
                        ZStack(alignment: .bottom) {
                            CameraPreviewRepresentable { code in
                                onScanned(code)
                            }
                            .ignoresSafeArea(edges: .bottom)

                            Text(NSLocalizedString("qr_scanner_hint", comment: ""))
                                .font(.footnote)
                                .padding(.horizontal, 16)
                                .padding(.vertical, 10)
                                .background(.ultraThinMaterial)
                                .clipShape(Capsule())
                                .padding(.bottom, 28)
                        }
                    case .notDetermined:
                        VStack(spacing: 16) {
                            ProgressView()
                            Text(NSLocalizedString("qr_permission_requesting", comment: ""))
                                .font(.subheadline)
                                .foregroundStyle(.secondary)
                        }
                        .task {
                            let granted = await AVCaptureDevice.requestAccess(for: .video)
                            authorizationStatus = granted ? .authorized : .denied
                        }
                    default:
                        VStack(spacing: 16) {
                            Image(systemName: "camera.fill")
                                .font(.system(size: 40))
                                .foregroundStyle(.secondary)
                            Text(NSLocalizedString("qr_permission_denied_title", comment: ""))
                                .font(.headline)
                            Text(NSLocalizedString("qr_permission_denied_body", comment: ""))
                                .font(.subheadline)
                                .foregroundStyle(.secondary)
                                .multilineTextAlignment(.center)
                                .padding(.horizontal)
                            #if os(iOS)
                            Button(NSLocalizedString("action_open_settings", comment: "")) {
                                if let url = URL(string: UIApplication.openSettingsURLString) {
                                    openURL(url)
                                }
                            }
                            .buttonStyle(.borderedProminent)
                            #endif
                            Button(NSLocalizedString("qr_paste_link_instead", comment: "")) {
                                showManualEntry = true
                            }
                            .buttonStyle(.bordered)
                        }
                        .padding()
                    }
                }
            }
            .navigationTitle(NSLocalizedString("action_scan_qr", comment: ""))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(NSLocalizedString("action_cancel", comment: "")) { dismiss() }
                }
                if cameraAvailable && !showManualEntry {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button(NSLocalizedString("qr_paste_short", comment: "")) {
                            showManualEntry = true
                        }
                    }
                }
            }
        }
    }

    private var cameraAvailable: Bool {
        AVCaptureDevice.default(for: .video) != nil
    }

    private var manualFallbackView: some View {
        Form {
            Section(
                header: Text(NSLocalizedString("qr_paste_section_title", comment: "")),
                footer: Text(NSLocalizedString("qr_paste_section_footer", comment: ""))
            ) {
                TextField("https://…/#pair=arkp_…", text: $manualLink)
                    .keyboardType(.URL)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                Button(NSLocalizedString("action_continue", comment: "")) {
                    let trimmed = manualLink.trimmingCharacters(in: .whitespacesAndNewlines)
                    guard !trimmed.isEmpty else { return }
                    onScanned(trimmed)
                }
                .disabled(manualLink.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
        }
    }
}

#if os(iOS)
/// Keeps all `AVCaptureSession` configuration, start, and stop calls serialized
/// off the main thread in a Swift 6-friendly wrapper.
private final class CaptureSessionController: @unchecked Sendable {
    private final class WeakDelegateBox: @unchecked Sendable {
        weak var value: (any AVCaptureMetadataOutputObjectsDelegate)?
        init(_ value: any AVCaptureMetadataOutputObjectsDelegate) {
            self.value = value
        }
    }

    let session = AVCaptureSession()
    private let sessionQueue = DispatchQueue(label: "com.masteryip.arkstudio.qr.session")
    private let metadataQueue = DispatchQueue(label: "com.masteryip.arkstudio.qr.metadata")
    private var configured = false

    func configureAndStart(delegate: any AVCaptureMetadataOutputObjectsDelegate) {
        let delegateBox = WeakDelegateBox(delegate)
        sessionQueue.async { [weak self] in
            guard let self else { return }
            if !self.configured {
                self.session.beginConfiguration()
                defer { self.session.commitConfiguration() }
                guard let device = AVCaptureDevice.default(for: .video),
                      let input = try? AVCaptureDeviceInput(device: device),
                      self.session.canAddInput(input) else {
                    return
                }
                self.session.addInput(input)

                let metadataOutput = AVCaptureMetadataOutput()
                guard self.session.canAddOutput(metadataOutput) else { return }
                self.session.addOutput(metadataOutput)
                metadataOutput.setMetadataObjectsDelegate(delegateBox.value, queue: self.metadataQueue)
                metadataOutput.metadataObjectTypes = [.qr]
                self.configured = true
            }
            if !self.session.isRunning {
                self.session.startRunning()
            }
        }
    }

    func stop() {
        sessionQueue.async { [weak self] in
            guard let self else { return }
            if self.session.isRunning {
                self.session.stopRunning()
            }
        }
    }
}

private struct CameraPreviewRepresentable: UIViewControllerRepresentable {
    let onScanned: (String) -> Void

    func makeUIViewController(context: Context) -> QrCameraViewController {
        let vc = QrCameraViewController()
        vc.onScanned = onScanned
        return vc
    }

    func updateUIViewController(_ uiViewController: QrCameraViewController, context: Context) {}
}

@MainActor
private final class QrCameraViewController: UIViewController, AVCaptureMetadataOutputObjectsDelegate {
    var onScanned: ((String) -> Void)?
    private let captureController = CaptureSessionController()
    private var previewLayer: AVCaptureVideoPreviewLayer?
    private var delivered = false

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .black

        let preview = AVCaptureVideoPreviewLayer(session: captureController.session)
        preview.videoGravity = .resizeAspectFill
        preview.frame = view.layer.bounds
        view.layer.addSublayer(preview)
        self.previewLayer = preview
    }

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        previewLayer?.frame = view.bounds
    }

    override func viewWillAppear(_ animated: Bool) {
        super.viewWillAppear(animated)
        delivered = false
        captureController.configureAndStart(delegate: self)
    }

    override func viewWillDisappear(_ animated: Bool) {
        super.viewWillDisappear(animated)
        captureController.stop()
    }

    nonisolated func metadataOutput(
        _ output: AVCaptureMetadataOutput,
        didOutput metadataObjects: [AVMetadataObject],
        from connection: AVCaptureConnection
    ) {
        let payload = metadataObjects
            .compactMap { $0 as? AVMetadataMachineReadableCodeObject }
            .first(where: { $0.type == .qr })?
            .stringValue
        guard let payload, !payload.isEmpty else { return }
        Task { @MainActor [weak self] in
            self?.deliverPayload(payload)
        }
    }

    private func deliverPayload(_ payload: String) {
        guard !delivered else { return }
        delivered = true
        captureController.stop()
        onScanned?(payload)
    }
}
#endif
