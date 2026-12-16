import BridgeKit
import LocalAuthentication
import SwiftUI

/// App entry view. Hosts the model, the optional Face ID lock, and a privacy cover for the app switcher.
public struct RootView: View {
    @State private var model = AppModel()
    @Environment(\.scenePhase) private var phase
    @AppStorage("appLock") private var appLock = true
    @State private var unlocked = false
    @State private var backgroundedAt: Date?

    public init() {}

    private var covered: Bool { phase != .active || (appLock && !unlocked) }

    public var body: some View {
        NavigationStack {
            if model.client == nil { SetupView() } else { AgentListView() }
        }
        .tint(Theme.tint)
        .accessibilityHidden(covered) // the cover is visual only; keep VoiceOver out of locked content
        .environment(model)
        .overlay {
            if covered {
                ZStack {
                    Rectangle().fill(.background)
                    if phase == .active {
                        Button("Unlock", systemImage: "faceid") { Task { await unlock() } }
                            .buttonStyle(.borderedProminent).controlSize(.large)
                    }
                }.ignoresSafeArea()
            }
        }
        .task {
            model.start()
            if appLock { await unlock() } else { unlocked = true }
        }
        .onChange(of: phase) { _, new in
            switch new {
            case .active:
                model.start()
                if appLock, let t = backgroundedAt, Date().timeIntervalSince(t) > 30 { unlocked = false; Task { await unlock() } }
                backgroundedAt = nil
            default:
                AuthWindow.shared.lockNow()
                if backgroundedAt == nil { backgroundedAt = Date() }
                if new == .background { model.stop() } // iOS suspends sockets anyway; stop cleanly
            }
        }
    }

    private func unlock() async {
        do {
            unlocked = try await LAContext().evaluatePolicy(.deviceOwnerAuthentication, localizedReason: "Unlock herdr")
        } catch { unlocked = false }
    }
}
