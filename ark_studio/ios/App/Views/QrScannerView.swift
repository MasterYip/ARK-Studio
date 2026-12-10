// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import SwiftUI
import AVFoundation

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
private struct CameraPreviewRepresentable: UIViewControllerRepresentable {
    let onScanned: (String) -> Void

    func makeUIViewController(context: Context) -> QrCameraViewController {
        let vc = QrCameraViewController()
        vc.onScanned = onScanned
        return vc
    }

    func updateUIViewController(_ uiViewController: QrCameraViewController, context: Context) {}
}

private final class QrCameraViewController: UIViewController, AVCaptureMetadataOutputObjectsDelegate {
    var onScanned: ((String) -> Void)?
    private let captureSession = AVCaptureSession()
    private var previewLayer: AVCaptureVideoPreviewLayer?
    private var delivered = false

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .black

        guard let device = AVCaptureDevice.default(for: .video),
              let input = try? AVCaptureDeviceInput(device: device),
              captureSession.canAddInput(input) else {
            return
        }
        captureSession.addInput(input)

        let metadataOutput = AVCaptureMetadataOutput()
        guard captureSession.canAddOutput(metadataOutput) else { return }
        captureSession.addOutput(metadataOutput)
        metadataOutput.setMetadataObjectsDelegate(self, queue: DispatchQueue.main)
        metadataOutput.metadataObjectTypes = [.qr]

        let preview = AVCaptureVideoPreviewLayer(session: captureSession)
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
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            self?.captureSession.startRunning()
        }
    }

    override func viewWillDisappear(_ animated: Bool) {
        super.viewWillDisappear(animated)
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            self?.captureSession.stopRunning()
        }
    }

    func metadataOutput(
        _ output: AVCaptureMetadataOutput,
        didOutput metadataObjects: [AVMetadataObject],
        from connection: AVCaptureConnection
    ) {
        guard !delivered,
              let first = metadataObjects.first as? AVMetadataMachineReadableCodeObject,
              first.type == .qr,
              let payload = first.stringValue,
              !payload.isEmpty else {
            return
        }
        delivered = true
        captureSession.stopRunning()
        onScanned?(payload)
    }
}
#endif
