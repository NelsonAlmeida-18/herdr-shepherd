#if os(iOS)
import AVFoundation
import BridgeKit
import SwiftUI

/// Camera sheet that returns the first QR code that is a valid herdr pairing offer. Other QR codes are ignored.
struct QRScannerSheet: View {
    let onOffer: (PairingOffer) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var problem: String?

    var body: some View {
        NavigationStack {
            ZStack {
                if let problem {
                    ContentUnavailableView("Can't scan", systemImage: "camera.metering.unknown", description: Text(problem))
                } else {
                    ScannerView { offer in dismiss(); onOffer(offer) }.ignoresSafeArea()
                    Text("Point at the QR code shown by herdr-bridge pair")
                        .font(.footnote).padding(8).background(.regularMaterial, in: Capsule())
                        .frame(maxHeight: .infinity, alignment: .bottom).padding(.bottom, 32)
                }
            }
            .navigationTitle("Scan pairing code").navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } } }
            .task {
                if AVCaptureDevice.default(for: .video) == nil { problem = "This device has no camera. Paste the pairing code instead." }
                else if !(await AVCaptureDevice.requestAccess(for: .video)) { problem = "Camera access is off for Herdr. Allow it in Settings, or paste the pairing code instead." }
            }
        }
    }
}

private struct ScannerView: UIViewControllerRepresentable {
    let onOffer: (PairingOffer) -> Void
    func makeUIViewController(context: Context) -> ScannerVC { let v = ScannerVC(); v.onOffer = onOffer; return v }
    func updateUIViewController(_ vc: ScannerVC, context: Context) {}
}

private final class ScannerVC: UIViewController, AVCaptureMetadataOutputObjectsDelegate {
    var onOffer: ((PairingOffer) -> Void)?
    private let session = AVCaptureSession()
    private var preview: AVCaptureVideoPreviewLayer?
    private var done = false

    override func viewDidLoad() {
        super.viewDidLoad()
        guard let cam = AVCaptureDevice.default(for: .video), let input = try? AVCaptureDeviceInput(device: cam), session.canAddInput(input) else { return }
        session.addInput(input)
        let out = AVCaptureMetadataOutput()
        guard session.canAddOutput(out) else { return }
        session.addOutput(out)
        out.setMetadataObjectsDelegate(self, queue: .main)
        out.metadataObjectTypes = [.qr]
        let layer = AVCaptureVideoPreviewLayer(session: session)
        layer.videoGravity = .resizeAspectFill
        view.layer.addSublayer(layer)
        preview = layer
    }

    override func viewDidLayoutSubviews() { super.viewDidLayoutSubviews(); preview?.frame = view.bounds }
    override func viewWillAppear(_ animated: Bool) { super.viewWillAppear(animated); DispatchQueue.global().async { self.session.startRunning() } }
    override func viewWillDisappear(_ animated: Bool) { super.viewWillDisappear(animated); DispatchQueue.global().async { self.session.stopRunning() } }

    func metadataOutput(_ output: AVCaptureMetadataOutput, didOutput objects: [AVMetadataObject], from connection: AVCaptureConnection) {
        guard !done, let s = (objects.first as? AVMetadataMachineReadableCodeObject)?.stringValue, let offer = PairingOffer.parse(s) else { return }
        done = true
        onOffer?(offer)
    }
}
#endif
