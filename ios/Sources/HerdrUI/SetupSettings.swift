import BridgeKit
import SwiftUI

#if canImport(UIKit)
import UIKit
func copyToClipboard(_ s: String) { UIPasteboard.general.setItems([["public.utf8-plain-text": s]], options: [.expirationDate: Date().addingTimeInterval(120)]) }
#else
import AppKit
func copyToClipboard(_ s: String) { NSPasteboard.general.clearContents(); NSPasteboard.general.setString(s, forType: .string) }
#endif

struct PairingCommands: View {
    let reader: (any RequestSigner)?
    let writer: (any RequestSigner)?

    private func cmd(_ s: any RequestSigner, _ scope: String) -> String {
        "herdr-bridge devices add --id \(s.keyID) --scope \(scope) --pub \(s.publicKeyBase64)"
    }

    var body: some View {
        ForEach([(reader, "read"), (writer, "write")], id: \.1) { signer, scope in
            if let signer {
                let c = cmd(signer, scope)
                VStack(alignment: .leading, spacing: 6) {
                    Text(scope == "read" ? "Read key (view only)" : "Write key (Face ID, then a short window)").font(.subheadline.weight(.medium))
                    Text(c).font(.system(.caption, design: .monospaced)).textSelection(.enabled)
                    Button("Copy command", systemImage: "doc.on.doc") { copyToClipboard(c) }.font(.footnote)
                }
                .padding(.vertical, 2)
            }
        }
    }
}

public struct SetupView: View {
    @Environment(AppModel.self) private var model
    @State private var url = ""
    @State private var reader: (any RequestSigner)?
    @State private var writer: (any RequestSigner)?
    @State private var error: String?
    @State private var scanning = false
    @State private var code = ""
    @State private var offer: PairingOffer?
    @State private var busy = false

    public init() {}

    public var body: some View {
        Form {
            Section {
                VStack(spacing: 10) {
                    Image(systemName: "qrcode.viewfinder").font(.system(size: 52, weight: .light)).foregroundStyle(.tint)
                    Text("Connect to your computer").font(.title2.weight(.semibold)).multilineTextAlignment(.center)
                    Text("Nothing is exposed to the internet. This phone reaches your computer over your private Tailscale network.")
                        .font(.subheadline).foregroundStyle(.secondary).multilineTextAlignment(.center)
                }
                .frame(maxWidth: .infinity).padding(.vertical, 8)
                .listRowBackground(Color.clear)
            }
            Section {
                Label("Press prefix + Option + P inside herdr", systemImage: "keyboard")
                Label("or run herdr-bridge pair in any terminal", systemImage: "terminal")
            } header: { Text("On your computer") } footer: {
                Text("The code works once and expires in 5 minutes.")
            }
            #if os(iOS)
            Section {
                Button { scanning = true } label: { Label("Scan QR code", systemImage: "camera.viewfinder").frame(maxWidth: .infinity, minHeight: 28) }
                    .buttonStyle(.borderedProminent).controlSize(.large)
                    .listRowInsets(EdgeInsets()).listRowBackground(Color.clear)
            }
            #endif
            Section {
                TextField("Or paste the pairing code", text: $code)
                    .accessibilityIdentifier("pairingCode")
                    #if os(iOS)
                    .textInputAutocapitalization(.never)
                    #endif
                    .autocorrectionDisabled()
                    .onSubmit { review(code) }
                if !code.isEmpty { Button("Continue") { review(code) } }
            }
            Section {
                DisclosureGroup("Pair manually (advanced)") {
                    manual
                }
            }
            if let error { Section { Text(error).foregroundStyle(.red) } }
        }
        .disabled(busy)
        .navigationTitle("Pair")
        #if os(iOS)
        .navigationBarTitleDisplayMode(.inline)
        #endif
        #if os(iOS)
        .fullScreenCover(isPresented: $scanning) { QRScannerSheet { offer = $0 } }
        #endif
        .confirmationDialog("Pair with \(offer?.host ?? "")?", isPresented: .init(get: { offer != nil }, set: { if !$0 { offer = nil } }), titleVisibility: .visible) {
            Button("Pair") { if let o = offer { Task { await pair(o) } } }
            Button("Cancel", role: .cancel) { offer = nil }
        } message: { Text("Only continue if you just ran the pair command on your own computer.") }
        .onAppear {
            reader = try? KeyVault.signer(id: KeyVault.readID, createIfMissing: false)
            writer = try? KeyVault.signer(id: KeyVault.writeID, createIfMissing: false)
            url = UserDefaults.standard.string(forKey: AppModel.urlKey) ?? ""
        }
    }

    @ViewBuilder private var manual: some View {
        TextField("https://my-mac.tailnet.ts.net", text: $url)
            #if os(iOS)
            .keyboardType(.URL).textInputAutocapitalization(.never)
            #endif
            .autocorrectionDisabled()
        Text("Run on the computer: tailscale serve --bg 7777").font(.footnote).foregroundStyle(.secondary)
        if reader == nil {
            Button("Create keys", systemImage: "key") { create() }
        } else {
            Label("Keys created on this device. They never leave it.", systemImage: "checkmark.seal")
            if reader?.isHardwareBacked == false {
                Label("No Secure Enclave here, keys are stored in the Keychain instead.", systemImage: "exclamationmark.triangle")
                    .foregroundStyle(.orange).font(.footnote)
            }
            PairingCommands(reader: reader, writer: writer)
            Button("Connect") { connect() }.buttonStyle(.borderedProminent).disabled(url.isEmpty)
        }
    }

    private func review(_ s: String) {
        error = nil
        guard let o = PairingOffer.parse(s) else { error = "That isn't a herdr pairing code."; return }
        offer = o
    }

    private func pair(_ o: PairingOffer) async {
        busy = true; defer { busy = false }
        guard create() else { return }
        do {
            try await Pairing.enroll(o, reader: reader!, writer: writer)
            code = ""
            UserDefaults.standard.set(o.base.absoluteString, forKey: AppModel.urlKey)
            model.configure(); model.start()
        } catch { self.error = (error as? LocalizedError)?.errorDescription ?? error.localizedDescription }
    }

    @discardableResult
    private func create() -> Bool {
        do {
            if (try? KeyVault.signer(id: KeyVault.readID, createIfMissing: false)) == nil {
                #if canImport(UIKit)
                KeyVault.newIdentity(deviceName: UIDevice.current.name)
                #else
                KeyVault.newIdentity(deviceName: "mac")
                #endif
            }
            reader = try KeyVault.signer(id: KeyVault.readID, createIfMissing: true)
            writer = try KeyVault.signer(id: KeyVault.writeID, createIfMissing: true)
            return true
        } catch {
            self.error = "Couldn't create the keys (\(error.localizedDescription)). Set a passcode and enroll Face ID or Touch ID in Settings (the write key needs it), then try again."
            return false
        }
    }

    private func connect() {
        error = nil
        let trimmed = url.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let u = URL(string: trimmed), let r = reader else { error = "Enter a valid address."; return }
        do { _ = try BridgeClient(base: u, reader: r, writer: writer) } catch { self.error = error.localizedDescription; return }
        UserDefaults.standard.set(trimmed, forKey: AppModel.urlKey)
        model.configure(); model.start()
    }
}

struct SettingsView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @AppStorage("appLock") private var appLock = true
    @AppStorage(AuthWindow.ttlKey) private var authTTL = AuthWindow.defaultTTL
    @State private var confirmReset = false
    @State private var bt: BluetoothLid?
    @State private var btError: String?

    var body: some View {
        Form {
            if let bt, bt.available {
                Section {
                    Toggle("Disconnect Bluetooth audio when the lid closes", isOn: Binding(get: { bt.enabled }, set: { setBT($0) }))
                        .disabled(model.client?.canWrite != true)
                } header: { Text("Computer") } footer: {
                    Text(btError ?? (model.client?.canWrite == true
                        ? "Headphones and earbuds only. Lets them switch back to your phone while the computer keeps running closed."
                        : "Pair the write key to change this."))
                }
            }
            Section("Connection") {
                LabeledContent("Bridge", value: UserDefaults.standard.string(forKey: AppModel.urlKey) ?? "-")
                LabeledContent("Status", value: model.link.label)
                LabeledContent("Keys", value: model.hardwareBacked ? "Secure Enclave" : "Keychain (software)")
            }
            Section("Privacy") {
                Toggle("Require Face ID to open", isOn: $appLock)
            }
            Section {
                Picker("Stay unlocked for", selection: $authTTL) {
                    Text("Every action").tag(0.0)
                    Text("30 seconds").tag(30.0)
                    Text("1 minute").tag(60.0)
                    Text("2 minutes").tag(120.0)
                    Text("5 minutes").tag(300.0)
                }
                .onChange(of: authTTL) { _, _ in AuthWindow.shared.lockNow() }
            } header: { Text("Approvals") } footer: {
                Text("One Face ID check covers approvals and prompts for this long. Leaving the app always ends it.")
            }
            Section {
                NavigationLink("Devices & activity") { SecurityView() }
            } footer: { Text("See paired devices and recent activity, revoke a phone, or cut everyone off.") }
            Section {
                DisclosureGroup("Authorized keys (advanced)") {
                    PairingCommands(reader: try? KeyVault.signer(id: KeyVault.readID, createIfMissing: false),
                                    writer: try? KeyVault.signer(id: KeyVault.writeID, createIfMissing: false))
                    Text("To revoke this phone, run: herdr-bridge devices rm --id \(KeyVault.writeID) (and \(KeyVault.readID))")
                        .font(.footnote).foregroundStyle(.secondary)
                }
            }
            Section {
                Button("Forget this computer", role: .destructive) { confirmReset = true }
            } footer: { Text("Deletes this phone's keys. Also revoke them on the computer.") }
        }
        .navigationTitle("Settings")
        .task { bt = try? await model.client?.bluetoothLid() }
        .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
        .confirmationDialog("Forget this computer?", isPresented: $confirmReset, titleVisibility: .visible) {
            Button("Delete keys and unpair", role: .destructive) { model.reset(); dismiss() }
        } message: { Text("Revoke this phone under Devices & activity first so its keys stop working on the computer.") }
    }

    private func setBT(_ on: Bool) {
        Task {
            do { bt = try await model.client?.setBluetoothLid(on); btError = nil }
            catch { btError = error.localizedDescription }
        }
    }
}
