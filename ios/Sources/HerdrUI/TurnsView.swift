import BridgeKit
import SwiftUI

/// What the agent changed in each of its recent turns, newest first. Read-only.
struct TurnsView: View {
    @Environment(AppModel.self) private var model
    let agent: Agent

    @State private var result: Turns?
    @State private var problem: String?

    var body: some View {
        List {
            if let problem { Section { Label(problem, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.red) } }
            if let r = result {
                if r.running {
                    Label("A turn is running now. It shows here when it ends.", systemImage: "gearshape.2.fill")
                        .font(.subheadline).foregroundStyle(.secondary)
                }
                ForEach(r.turns) { t in
                    NavigationLink { TurnDiffView(agent: agent, turn: t) } label: { row(t) }
                }
            }
        }
        .overlay {
            if let r = result, r.turns.isEmpty, !r.running {
                ContentUnavailableView("No turns yet", systemImage: "clock.arrow.circlepath",
                                       description: Text("Turns that change files appear here after the agent finishes them."))
            } else if result == nil && problem == nil { ProgressView() }
        }
        .navigationTitle("Turns")
        #if os(iOS)
        .navigationBarTitleDisplayMode(.inline)
        #endif
        .refreshable { await load() }
        .task { await load() }
    }

    private func row(_ t: Turn) -> some View {
        HStack {
            VStack(alignment: .leading, spacing: 2) {
                Text("Turn \(t.n)").font(.headline)
                if let d = t.startedAt { Text("\(d, style: .relative) ago").font(.caption).foregroundStyle(.secondary) }
            }
            Spacer()
            if t.running { ProgressView().accessibilityLabel("Running") }
            Text(t.files == 1 ? "1 file" : "\(t.files) files").font(.subheadline).foregroundStyle(.secondary).monospacedDigit()
        }
        .frame(minHeight: 44)
        .accessibilityElement(children: .combine)
    }

    private func load() async {
        guard let client = model.client else { return }
        do { result = try await client.turns(agent.paneId); problem = nil }
        catch { problem = (error as? LocalizedError)?.errorDescription ?? error.localizedDescription }
    }
}

/// One turn's diff, file by file, in the same viewer as the live changes.
struct TurnDiffView: View {
    @Environment(AppModel.self) private var model
    let agent: Agent
    let turn: Turn

    @State private var diffs: [FileDiff]?
    @State private var truncated = false
    @State private var problem: String?

    var body: some View {
        List {
            if let problem { Section { Label(problem, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.red) } }
            if let diffs {
                Section {
                    ForEach(diffs) { d in
                        NavigationLink { FileDiffView(agent: agent, diff: d, readOnly: true) } label: { row(d) }
                    }
                } footer: { if truncated { Text("The diff is large; the end is cut off.") } }
            }
        }
        .overlay {
            if let diffs, diffs.isEmpty { ContentUnavailableView("No visible changes", systemImage: "doc") }
            else if diffs == nil && problem == nil { ProgressView() }
        }
        .navigationTitle("Turn \(turn.n)")
        #if os(iOS)
        .navigationBarTitleDisplayMode(.inline)
        #endif
        .task {
            guard let client = model.client else { return }
            do {
                let r = try await client.turnDiff(turn.n, pane: agent.paneId)
                diffs = parseDiff(r.diff); truncated = r.truncated
            } catch { problem = (error as? LocalizedError)?.errorDescription ?? error.localizedDescription }
        }
    }

    private func row(_ d: FileDiff) -> some View {
        HStack {
            VStack(alignment: .leading, spacing: 2) {
                Text((d.path as NSString).lastPathComponent).lineLimit(1)
                Text(d.path).font(.caption).foregroundStyle(.secondary).lineLimit(1).truncationMode(.head)
            }
            Spacer()
            Text("+\(d.additions)").foregroundStyle(.green)
            Text("−\(d.deletions)").foregroundStyle(.red)
        }
        .font(.subheadline.monospacedDigit())
        .frame(minHeight: 44)
        .accessibilityElement(children: .combine)
    }
}
