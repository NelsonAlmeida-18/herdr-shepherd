import BridgeKit
import SwiftUI

/// Free-text notes kept on the computer for this agent session; the Mac side can add them too (`herdr-bridge notes`).
struct NotesView: View {
    @Environment(AppModel.self) private var model
    let agent: Agent

    @State private var notes: [SessionNote]?
    @State private var draft = ""
    @State private var problem: String?
    @FocusState private var focused: Bool

    private var canWrite: Bool { model.client?.canWrite == true }

    var body: some View {
        List {
            if let problem { Section { Label(problem, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.red).font(.footnote) } }
            if canWrite {
                Section {
                    TextField("Write a note…", text: $draft, axis: .vertical).lineLimit(1...6).focused($focused)
                    Button("Save note") { save() }.disabled(draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
            Section {
                ForEach(notes ?? []) { n in
                    VStack(alignment: .leading, spacing: 4) {
                        Text(n.text).textSelection(.enabled)
                        Text("\(n.from == "pc" ? "Computer" : "Phone") · \(n.date.map { $0.formatted(date: .abbreviated, time: .shortened) } ?? "")")
                            .font(.footnote).foregroundStyle(.secondary)
                    }
                    .swipeActions { if canWrite { Button("Delete", role: .destructive) { remove(n) } } }
                }
            } footer: {
                if !canWrite { Text("Read-only. Pair the write key in Settings to add notes.") }
            }
        }
        .overlay { if notes?.isEmpty == true { ContentUnavailableView("No notes yet", systemImage: "note.text") } else if notes == nil && problem == nil { ProgressView() } }
        .navigationTitle("Notes")
        #if os(iOS)
        .navigationBarTitleDisplayMode(.inline)
        #endif
        .task { await load() }
    }

    private func load() async {
        do { notes = try await model.client?.notes(agent.paneId); problem = nil } catch { problem = message(error) }
    }

    private func save() {
        let text = draft
        Task {
            do { notes = try await model.client?.addNote(text, pane: agent.paneId); draft = ""; problem = nil; focused = false } catch { problem = message(error) }
        }
    }

    private func remove(_ n: SessionNote) {
        Task { do { notes = try await model.client?.deleteNote(n.id, pane: agent.paneId); problem = nil } catch { problem = message(error) } }
    }

    private func message(_ e: Error) -> String { (e as? LocalizedError)?.errorDescription ?? e.localizedDescription }
}
