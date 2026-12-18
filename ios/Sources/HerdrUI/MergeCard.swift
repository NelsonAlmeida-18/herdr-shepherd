import BridgeKit
import SwiftUI

/// Pull request status for the agent's branch. Hidden when there is no PR.
struct MergeCard: View {
    @Environment(AppModel.self) private var model
    let agent: Agent

    @State private var pr: PullRequest?
    @State private var loading = false
    @State private var stale = false

    var body: some View {
        Group {
            if let pr { card(pr) }
        }
        .task(id: agent.id) { await load() }
    }

    private func card(_ pr: PullRequest) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text(pr.title).font(.subheadline.weight(.semibold)).lineLimit(1)
                Text("#\(pr.number)").font(.subheadline.monospacedDigit()).foregroundStyle(.secondary)
                Spacer(minLength: 4)
                badge(pr.readiness)
                if loading { ProgressView() } else {
                    Button { Task { await load() } } label: {
                        Label("Refresh pull request", systemImage: "arrow.clockwise").labelStyle(.iconOnly).frame(minWidth: 44, minHeight: 44)
                    }
                }
            }
            Text(summary(pr)).font(.caption).foregroundStyle(.secondary).monospacedDigit()
            ForEach(pr.reasons, id: \.self) { Label($0, systemImage: "exclamationmark.circle").font(.caption).foregroundStyle(.secondary) }
            if stale { Text("Couldn't refresh. Showing the last result.").font(.caption).foregroundStyle(.orange) }
        }
        .padding(.top, 2)
    }

    private func summary(_ pr: PullRequest) -> String {
        let checks = "\(pr.count("pass")) passing · \(pr.count("fail")) failing · \(pr.count("pending")) pending"
        return "\(checks) · threads \(pr.threadsKnown ? String(pr.unresolvedThreads) : "unknown") · \(pr.openTodos) to-do\(pr.openTodos == 1 ? "" : "s")"
    }

    private func badge(_ r: PullRequest.Readiness) -> some View {
        let (text, symbol, color): (String, String, Color) = switch r {
        case .ready: ("Ready", "checkmark.seal.fill", .green)
        case .blocked: ("Blocked", "xmark.octagon.fill", .red)
        case .unconfirmed: ("Not confirmed", "questionmark.circle.fill", .orange)
        }
        return Label(text, systemImage: symbol).font(.caption.weight(.semibold)).foregroundStyle(color)
            .padding(.horizontal, 8).padding(.vertical, 4)
            .background(color.opacity(0.14), in: Capsule())
    }

    private func load() async {
        guard let client = model.client else { return }
        loading = true; defer { loading = false }
        do { pr = try await client.merge(agent.paneId); stale = false }
        catch { stale = pr != nil } // no PR or no GitHub access: stay out of the way
    }
}
