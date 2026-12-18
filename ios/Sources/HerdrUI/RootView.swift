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
    @State private var path = NavigationPath()

    public init() {}

    private var covered: Bool { phase != .active || (appLock && !unlocked) }

    public var body: some View {
        NavigationStack(path: $path) {
            if model.client == nil { SetupView() } else { AgentListView() }
        }
        .tint(Theme.tint)
        .onChange(of: model.openPane) { openPendingPane() }
        .onChange(of: model.agents) { openPendingPane() } // a cold launch from an alert arrives before the list loads
        // Only opens the agent; nothing is answered from a link.
        .onOpenURL { u in
            if let c = URLComponents(url: u, resolvingAgainstBaseURL: false), c.scheme == "herdrbridge", c.host == "agent" {
                model.openPane = c.queryItems?.first { $0.name == "p" }?.value
            }
        }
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

    private func openPendingPane() {
        guard let p = model.openPane, let a = model.agents.first(where: { $0.paneId == p }) else { return }
        model.openPane = nil
        path = NavigationPath([a])
    }

    private func unlock() async {
        do {
            unlocked = try await LAContext().evaluatePolicy(.deviceOwnerAuthentication, localizedReason: "Unlock herdr")
        } catch { unlocked = false }
    }
}
