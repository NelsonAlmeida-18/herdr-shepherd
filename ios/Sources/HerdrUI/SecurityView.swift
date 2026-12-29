import BridgeKit
import SwiftUI

struct SecurityView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var devices: [DeviceInfo] = []
    @State private var audit: [AuditEntry] = []
    @State private var error: String?
    @State private var loaded = false
    @State private var revoking: (name: String, id: String, isSelf: Bool)?
    @State private var confirmPanic = false

    private var canWrite: Bool { model.client?.canWrite == true }
    private var names: [String] { Array(Set(devices.map(\.name))).sorted() }

    var body: some View {
        List {
            if let error { Section { Label(error, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.red).font(.footnote) } }
            Section {
                if !loaded { ProgressView() }
                ForEach(names, id: \.self) { n in
                    let keys = devices.filter { $0.name == n }
                    let isSelf = keys.contains { $0.`self` }
                    HStack {
                        VStack(alignment: .leading) {
                            Text(n + (isSelf ? " · this phone" : ""))
                            Text(keys.map(\.scope).joined(separator: " + ")).font(.footnote).foregroundStyle(.secondary)
                        }
                        Spacer()
                        if canWrite { Button("Revoke", role: .destructive) { revoking = (n, keys[0].id, isSelf) }.buttonStyle(.borderless) }
                    }
                }
            } header: { Text("Paired devices") } footer: {
                if !canWrite { Text("This phone is read-only, so it can't revoke devices. Use herdr-bridge devices rm on the computer.") }
            }
            Section("Recent activity") {
                if loaded && audit.isEmpty { Text("Nothing yet.").foregroundStyle(.secondary) }
                ForEach(audit) { e in
                    VStack(alignment: .leading, spacing: 2) {
                        Text("\((e.time ?? "").prefix(19).replacingOccurrences(of: "T", with: " "))  \(e.key ?? "")")
                        Text("\(e.method.map { "\($0) \(e.path ?? "")" } ?? e.msg)  \(e.status.map(String.init) ?? "")")
                    }
                    .font(.system(.caption2, design: .monospaced))
                    .foregroundStyle((e.status ?? 200) >= 400 || e.msg == "panic" ? Color.red : Color.primary)
                }
            }
            if canWrite {
                Section {
                    Button("Panic: revoke every device", role: .destructive) { confirmPanic = true }
                }
            }
        }
        .navigationTitle("Devices & activity")
        .task { await load() }
        .confirmationDialog(revoking.map { $0.isSelf ? "Revoke this phone?" : "Revoke \($0.name)?" } ?? "", isPresented: Binding(get: { revoking != nil }, set: { if !$0 { revoking = nil } }), titleVisibility: .visible) {
            Button("Revoke", role: .destructive) { if let r = revoking { act(removesSelf: r.isSelf) { try await $0.revoke(r.id) } } }
        } message: { Text("That device stops working immediately.") }
        .confirmationDialog("Revoke every device?", isPresented: $confirmPanic, titleVisibility: .visible) {
            Button("Revoke all", role: .destructive) { act(removesSelf: true) { try await $0.panic() } }
        } message: { Text("Every phone, including this one, is cut off at once. Pairing again needs your computer.") }
    }

    private func load() async {
        guard let c = model.client else { return }
        do {
            devices = try await c.devices()
            // Routine polling is hidden: only writes, failures and security events are interesting.
            audit = Array(try await c.audit(limit: 200).filter { $0.method != "GET" || ($0.status ?? 200) >= 400 }.prefix(40))
            error = nil
        } catch { self.error = (error as? LocalizedError)?.errorDescription ?? error.localizedDescription }
        loaded = true
    }

    private func act(removesSelf: Bool, _ f: @escaping (BridgeClient) async throws -> Void) {
        guard let c = model.client else { return }
        Task {
            do {
                try await f(c)
                if removesSelf { model.reset(); return }
                await load()
            } catch is CancellationError {
            } catch { self.error = (error as? LocalizedError)?.errorDescription ?? "Face ID was cancelled or the request failed." }
        }
    }
}
