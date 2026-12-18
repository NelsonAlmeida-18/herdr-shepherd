import BridgeKit
import SwiftUI

/// Timed auto-approve for low-risk prompts. Only shown when the Mac's owner opted in.
struct AutoApproveControl: View {
    @Environment(AppModel.self) private var model
    let agent: Agent

    @State private var status: AutoApproveStatus?
    @State private var problem: String?
    @State private var busy = false

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let s = status, s.available {
                if s.enabled {
                    HStack {
                        Label(enabledText(s), systemImage: "checkmark.shield.fill").font(.footnote).foregroundStyle(.green)
                        Spacer(minLength: 8)
                        Button("Stop", role: .destructive) { set(0) }.buttonStyle(.bordered).frame(minHeight: 44)
                    }
                } else {
                    Menu {
                        Section("Only approves low-risk, read-only commands") {
                            ForEach([5, 15, 60], id: \.self) { m in Button("\(m) minutes") { set(m) } }
                        }
                    } label: {
                        Label("Auto-approve…", systemImage: "checkmark.shield").font(.footnote).frame(minHeight: 44)
                    }
                }
            }
            if let problem { Label(problem, systemImage: "exclamationmark.triangle.fill").font(.footnote).foregroundStyle(.red) }
        }
        .disabled(busy)
        .task(id: agent.id) {
            while !Task.isCancelled {
                await load()
                try? await Task.sleep(for: .seconds(15))
            }
        }
    }

    private func enabledText(_ s: AutoApproveStatus) -> String {
        let until = s.untilDate.map { $0.formatted(date: .omitted, time: .shortened) } ?? "the timer ends"
        return "Auto-approving safe read-only commands until \(until)" + ((s.approved ?? 0) > 0 ? " · \(s.approved ?? 0) approved" : "")
    }

    private func load() async {
        guard let client = model.client else { return }
        if let s = try? await client.autoApprove(agent.paneId) { status = s }
    }

    private func set(_ minutes: Int) {
        guard let client = model.client else { return }
        busy = true; problem = nil
        Task {
            defer { busy = false }
            do { try await client.setAutoApprove(minutes: minutes, pane: agent.paneId) }
            catch { problem = (error as? LocalizedError)?.errorDescription ?? error.localizedDescription }
            await load()
        }
    }
}
