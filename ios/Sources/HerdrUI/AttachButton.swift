import BridgeKit
import PhotosUI
import SwiftUI

/// Picks a photo, shrinks it, uploads it to the Mac and hands back the saved path.
/// Nothing is sent to the agent: the caller adds the path to the draft.
struct AttachButton: View {
    @Environment(AppModel.self) private var model
    let pane: String
    let onUploaded: (String) -> Void
    let onError: (String) -> Void

    #if os(iOS)
    @State private var item: PhotosPickerItem?
    @State private var uploading = false
    static let maxBytes = 4_500_000 // the bridge accepts 5 MB; stay clear of it

    var body: some View {
        Group {
            if uploading { ProgressView().frame(width: 44, height: 44).accessibilityLabel("Uploading image") }
            else {
                PhotosPicker(selection: $item, matching: .images) {
                    Label("Attach image", systemImage: "photo").labelStyle(.iconOnly).font(.title3).frame(width: 44, height: 44)
                }
            }
        }
        .onChange(of: item) { _, new in if let new { Task { await upload(new) } } }
    }

    private func upload(_ picked: PhotosPickerItem) async {
        uploading = true
        defer { uploading = false; item = nil }
        do {
            guard let client = model.client, let raw = try await picked.loadTransferable(type: Data.self),
                  let jpeg = Self.compress(raw) else { throw BridgeError.server("Couldn't read that image.") }
            onUploaded(try await client.upload(jpeg, pane: pane).path)
        } catch { onError((error as? LocalizedError)?.errorDescription ?? error.localizedDescription) }
    }

    /// Longest side 1600 px, JPEG under `maxBytes`: lowers quality first, then size.
    static func compress(_ data: Data) -> Data? {
        guard let img = UIImage(data: data) else { return nil }
        var size = fittedSize(CGSize(width: img.size.width * img.scale, height: img.size.height * img.scale))
        while size.width >= 1 && size.height >= 1 {
            let f = UIGraphicsImageRendererFormat(); f.scale = 1; f.opaque = true
            let scaled = UIGraphicsImageRenderer(size: size, format: f).image { _ in img.draw(in: CGRect(origin: .zero, size: size)) }
            for q in [0.8, 0.6, 0.4] { if let d = scaled.jpegData(compressionQuality: q), d.count < maxBytes { return d } }
            size = CGSize(width: (size.width / 2).rounded(), height: (size.height / 2).rounded())
        }
        return nil
    }
    #else
    var body: some View { EmptyView() }
    #endif
}
