import BridgeKit
import SwiftUI

/// Read-only view of a plain pane (shell, editor): what you did on the computer, nothing can be sent back.
struct TerminalDetailView: View {
    @Environment(AppModel.self) private var model
    let terminal: Terminal

    @State private var screen: Screen?
    @State private var updated = Date()
    @State private var problem: String?
    @State private var lines = 200

    var body: some View {
        ScrollView {
            ScreenCard(text: screen?.text ?? "", older: screen?.truncated == true && lines < ScreenCard.maxLines) { lines = ScreenCard.next(lines) }
        }
        .defaultScrollAnchor(.bottom)
        .background(Theme.ground)
        .overlay { if screen == nil && problem == nil { ProgressView() } }
        .safeAreaInset(edge: .top, spacing: 0) { strip }
        .navigationTitle(terminal.displayName)
        #if os(iOS)
        .navigationBarTitleDisplayMode(.inline)
        #endif
        .task(id: terminal.id) {
            while !Task.isCancelled {
                await load()
                try? await Task.sleep(for: .seconds(1))
            }
        }
    }

    private var strip: some View {
        HStack {
            Label("Read-only", systemImage: "eye").font(.footnote.weight(.medium))
            Spacer()
            if let problem {
                Label(problem, systemImage: "exclamationmark.triangle.fill").font(.footnote).foregroundStyle(.red).lineLimit(1)
            } else {
                TimelineView(.periodic(from: .now, by: 1)) { ctx in
                    let age = Int(ctx.date.timeIntervalSince(updated))
                    Text(age < 6 ? "Live" : "Updated \(age)s ago").font(.footnote).monospacedDigit()
                        .foregroundStyle(age < 15 ? Color.secondary : Color.orange)
                }
            }
        }
        .padding(.horizontal).padding(.vertical, 10)
        .background(.bar)
    }

    private func load() async {
        guard let client = model.client else { return }
        do {
            screen = try await client.screen(terminal.paneId, lines: lines, terminal: true)
            updated = Date(); problem = nil
        } catch { problem = (error as? LocalizedError)?.errorDescription ?? error.localizedDescription }
    }
}
